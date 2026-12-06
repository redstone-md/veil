# Performance

This document describes how Veil's data path is built for throughput
and low resource use, how it compares with Xray-core, and which knobs
operators can turn. Every number here is reproducible with
[`tools/bench`](../tools/bench/README.md).

> **Alpha caveat.** These are loopback micro-benchmarks on one
> machine. They measure the *cost* of moving bytes through each proxy,
> not what a real censored link will deliver. Treat them as relative
> numbers.

---

## 1. Results

**Setup.** 4 vCPU Intel Xeon @ 2.30 GHz (AES-NI), Linux 6.18, Go 1.25.
Client, server, load generator and target all share those 4 cores.
Xray 25.10.15 built from source, configured as VLESS + REALITY +
`xtls-rprx-vision` (the reference anti-censorship setup); Veil on its
TLS-Reality transport. Both fronted by a local SOCKS5 inbound. Mean of
two runs; individual runs vary by about ±10 %.

| Metric (loopback, Reality)              | **Veil (this release)** | Xray (VLESS+REALITY+Vision) | Veil (previous) |
|-----------------------------------------|------------------------:|----------------------------:|----------------:|
| Download, 1 flow                        | **6.7 Gbit/s**          | 2.6 Gbit/s                  | 3.0 Gbit/s      |
| Upload, 1 flow                          | **6.8 Gbit/s**          | 6.1 Gbit/s                  | 2.7 Gbit/s      |
| Download, 8 parallel flows              | **6.8 Gbit/s**          | 3.3 Gbit/s                  | 3.2 Gbit/s      |
| CPU for the whole suite, server         | 4.7 s                   | 4.6 s                       | 10.7 s          |
| CPU for the whole suite, client         | 4.6 s                   | 4.7 s                       | 11.5 s          |
| New connection → first byte (p50)       | **0.44 ms**             | 2.27 ms                     | 0.73 ms         |
| 64-byte echo round trip, p50 / p99      | 0.22 / 0.34 ms          | **0.19 / 0.31 ms**          | 0.29 / 0.49 ms  |
| RSS with 500 idle connections, server   | **50 MiB**              | 79 MiB                      | 57 MiB          |
| RSS with 500 idle connections, client   | **40 MiB**              | 83 MiB                      | 59 MiB          |

How to read it:

- **CPU seconds are per identical workload** (the suite moves the same
  ~3 GiB through each proxy), so they compare directly as cost per
  gigabyte. Veil now matches Xray — while encrypting every byte twice
  (the Reality TLS layer *and* the Noise/AES-GCM session layer that
  provides Veil's actual authentication) — and uses less than half the
  CPU of the previous release.
- **Connection setup** is ~5x faster than Xray because Veil multiplexes
  every flow over one authenticated session: a new flow is one
  `STREAM_OPEN` frame, with no TCP or TLS handshake to the server.
- **Small-message latency** is the one place Xray is still slightly
  ahead (~30 µs on loopback): a multiplexed session hands each frame
  from the shared reader to the stream's consumer goroutine. On any
  real link this is noise next to the network RTT.

### Other transports and ciphers

| Veil, loopback        | Down 1× | Up 1×  | Down 8× | CPU srv / cli |
|-----------------------|--------:|-------:|--------:|--------------:|
| Reality, AES-256-GCM  | 6.7 Gb  | 6.8 Gb | 6.8 Gb  | 4.7 / 4.6 s   |
| Reality, ChaCha20 (`VEIL_CIPHER=chacha`) | 5.6 Gb | 5.2 Gb | 5.2 Gb | 6.1 / 6.0 s |
| WSS                   | 6.4 Gb  | 3.6 Gb | 5.5 Gb  | 6.6 / 6.6 s   |
| QUIC                  | 2.6 Gb  | 2.4 Gb | 2.5 Gb  | 13.5 / 14.1 s |

QUIC is a userspace transport (quic-go) and costs roughly 3x the CPU
per byte of the TCP-based ones; prefer Reality or WSS where UDP is not
specifically needed.

### Single flow over a high-latency path

A userspace relay adds a fixed delay in each direction (256 MiB
transfer, so the window ramp-up is included):

| RTT    | Veil (this release) | Veil (previous) | Xray |
|-------:|--------------------:|----------------:|-----:|
| 50 ms  | **1.5 Gbit/s**      | 0.04 Gbit/s     | 0.89 Gbit/s down |
| 100 ms | 0.8 Gbit/s          | —               | 0.86 Gbit/s down |
| 200 ms | 0.39 Gbit/s         | —               | 0.76 Gbit/s down |

The previous release was hard-capped at **~40 Mbit/s per flow on a
50 ms path**: its 256 KiB stream window was meant to grow, but growth
only triggered when the receive buffer overflowed, which a
well-behaved peer never lets happen. The window now auto-tunes from
the measured RTT (section 2.4).

Caveat: the relay is not a real network. It buffers without limit and
has no TCP congestion control, which favours proxies without
application-level flow control — through it Xray's *upload* reaches
3-5 Gbit/s at 100-200 ms, which no real TCP connection with default
Linux buffers (≤ 6 MiB, i.e. ≈ 240 Mbit/s at 200 ms) could do. On a
real path both proxies are additionally bounded by the TCP window of
the outer connection; see the sysctl tuning in section 3.

---

## 2. What makes the data path fast

The path a byte takes: application → SOCKS5 / TUN → `Stream.Write` →
`SecureChannel` (seal) → transport (TLS / WSS / QUIC) → network →
transport → `SecureChannel` (open) → session dispatcher → `Stream`
receive queue → relay → upstream socket.

### 2.1 Zero allocations per record

- Frames are encoded **directly into the write buffer** and sealed
  **in place** (`Seal(dst = plaintext[:0])`); records are read into a
  pooled buffer and opened in place. The session benchmarks report
  **0 allocs/op** (the previous path allocated 33–53 objects per 64 KiB
  write).
- `flynn/noise` allocates a fresh nonce slice on every
  Encrypt/Decrypt; the transport phase uses an equivalent
  allocation-free CipherState (byte-for-byte identical ChaCha output —
  pinned by `TestChaChaWireCompat`).
- `bufpool` uses power-of-two classes from 512 B to 4 MiB and stores
  the backing-array pointer, so a Get/Put round trip allocates nothing
  (the classic `sync.Pool.Put([]byte)` allocates a slice header).

### 2.2 Group-commit write coalescing

Every sender appends its sealed records to one pooled buffer under a
short critical section. The first sender to find no flush in progress
becomes the flusher and writes the whole buffer — including whatever
other streams appended meanwhile — with a single transport `Write`.
Under load, N small frames from N goroutines become one syscall; an
uncontended sender still goes straight to the wire (no Nagle timer,
no added latency). The queue is bounded (256 KiB) so transport
back-pressure still reaches writers.

`Stream.Write` seals up to 64 KiB (five records) per critical section.
On the Reality transport, `crypto/tls` would still issue one socket
write per TLS record, so a "cork" gathers the records of one batch
into one `write(2)`.

### 2.3 AES-256-GCM when the hardware has it

The Noise XK handshake stays `25519_ChaChaPoly_BLAKE2s`, but its
encrypted message-2/3 payloads now carry a tiny capability exchange
([PROTOCOL.md §3.7](PROTOCOL.md)). When both peers have hardware AES,
the transport phase switches to AES-256-GCM (HKDF-derived keys) —
3-5x cheaper per byte than ChaCha20-Poly1305 on AES-NI / ARMv8-CE.
Phones without AES instructions keep ChaCha, which is faster there.
Older peers send and ignore empty payloads, so all combinations
interoperate.

### 2.4 Flow control that follows the path

- **Fewer control frames.** WINDOW_UPDATE goes out once per quarter
  window consumed (as in quic-go), instead of — in practice — once per
  data frame.
- **RTT-driven auto-tuning.** Each side PINGs on session start and
  every 20 s; the echoed timestamp gives a smoothed RTT. When a stream
  consumes half its window in under two RTTs, the window is the
  bottleneck and doubles, up to 16 MiB. Slow consumers never trigger
  growth, so they never pin large buffers.
- **No head-of-line blocking.** Frame delivery never blocks the shared
  dispatcher; a peer that overruns its window gets that one stream
  aborted.

### 2.5 Memory proportional to data in flight

- The per-stream receive buffer used to be a 256 KiB ring allocated
  when the stream opened (50 MiB for a browser with 200 keep-alive
  connections). It is now a chunk queue that holds memory only for
  bytes actually waiting, and hands large decrypted records over
  **zero-copy**.
- The relay (`internal/relay`) never holds a buffer for an idle
  connection: on Unix it attempts a non-blocking read into a pooled
  buffer and returns the buffer *before* parking on the netpoller.
  Received data is written to the socket straight from the record
  buffers, vectored (`writev`) when several are queued.
- The write-coalescing buffer is returned to the pool whenever a
  session goes quiet.

### 2.6 Client-side shortcuts

- In TUN mode (Android `VpnService`, iOS `NEPacketTunnelProvider`,
  Windows Wintun) tun2socks flows open session streams **in-process**
  instead of looping through the local SOCKS5 listener — one loopback
  TCP connection, a SOCKS negotiation and two copies saved per flow.
- Per-flow INFO logging (server forwarder, tun2socks) is off by
  default: it cost CPU and wrote browsing metadata to logs.

---

## 3. Operator tuning

### Kernel (server)

The GUI installer writes `/etc/sysctl.d/99-veil.conf` (opt-out via
`tune_network: false` in the install plan). To apply by hand:

```ini
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
net.core.rmem_max = 16777216
net.core.wmem_max = 16777216
net.ipv4.tcp_rmem = 4096 131072 16777216
net.ipv4.tcp_wmem = 4096 65536 16777216
net.ipv4.tcp_slow_start_after_idle = 0
net.ipv4.tcp_mtu_probing = 1
net.core.somaxconn = 4096
```

```bash
sudo modprobe tcp_bbr; sudo sysctl --system
```

The server asks for BBR on each Reality and WSS connection itself,
so it gets BBR wherever the kernel has the `tcp_bbr` module, even in
a container that keeps cubic as its default; the `listening` log line
names the algorithm, and a warning says when it is not BBR. It also
stops each connection taking writes once about 128 KiB are unsent
(`TCP_NOTSENT_LOWAT`, a threshold the write in progress can pass),
so a download does not queue megabytes in the kernel ahead of every
other stream of the session. Clients tune their outer connection the
same way, which keeps an upload from doing the same on the phone.

BBR is the single biggest win on lossy international paths; the
buffer ceilings let one TCP connection (which carries the whole Veil
session) fill a 100-200 ms path, and `rmem_max` also satisfies
quic-go's request for ~7 MiB UDP buffers. Raise the open-file limit
too (`LimitNOFILE=65535` in the systemd unit the installer writes).

### Environment variables

| Variable          | Effect |
|-------------------|--------|
| `VEIL_CIPHER`     | `aes` / `chacha` forces the transport-cipher offer (default: auto-detect hardware AES). |
| `VEIL_LOG_LEVEL`  | `debug` / `info` / `warn` / `error` for the CLI (default `info`). |
| `VEIL_PPROF_ADDR` | e.g. `127.0.0.1:6060` serves `net/http/pprof` (loopback binds only), in both the CLI and libveil. |
| `GOMEMLIMIT`      | Standard Go soft memory limit, e.g. `GOMEMLIMIT=200MiB` on a small VPS: the GC works harder instead of growing the heap. |
| `GOGC`            | Standard Go GC target; the data path barely allocates, so the default is fine. |

### Choosing a transport

Reality and WSS are the cheapest per byte. QUIC costs ~3x the CPU
(userspace congestion control, per-packet crypto) but survives
networks that throttle long-lived TCP. MASQUE adds HTTP/3 framing on
top of QUIC.

### Profiling

```bash
VEIL_PPROF_ADDR=127.0.0.1:6060 veil serve --config server.yaml &
go tool pprof -top http://127.0.0.1:6060/debug/pprof/profile?seconds=10
go tool pprof -sample_index=inuse_space -top http://127.0.0.1:6060/debug/pprof/heap
```

`veil connect --stats 10s` prints a one-line summary (throughput,
RTT, cipher, open streams, reconnects) on the client.

---

## 4. Known gaps

- **Double encryption on TLS transports.** The outer TLS layer is
  camouflage; Noise is the trust anchor, because the Reality
  certificate is forged and clients skip its verification. Removing a
  layer (binding the TLS session to the Noise keys so the inner AEAD
  can go) would cut CPU further and needs a protocol revision plus
  review.
- **No splice for inner TLS.** Xray's Vision passes the payload of
  inner TLS 1.3 connections through without re-encryption; Veil
  re-encrypts everything. Not obviously compatible with Veil's
  padding / mimicry goals.
- **Two goroutines per relayed connection** (one per direction). At
  tens of thousands of concurrent connections the stacks dominate
  RSS; an event-loop relay would trade code simplicity for memory.
- **Echo latency** is ~15 % above Xray on loopback (see above).
