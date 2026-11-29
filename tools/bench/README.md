# Veil benchmark harness

Reproducible loopback benchmark that puts Veil and, optionally,
[Xray-core](https://github.com/XTLS/Xray-core) (VLESS + REALITY +
`xtls-rprx-vision`, the de-facto reference for censorship-resistant
proxies) through the same workload on the same machine.

Results and their interpretation live in
[docs/PERFORMANCE.md](../../docs/PERFORMANCE.md).

## What runs

```
benchtool run ──SOCKS5──▶ client ──(transport)──▶ server ──TCP──▶ benchtool target
                                     │
                                     └─ optional: benchtool delay (adds RTT)
```

- `benchtool dest` — a TLS 1.3 / h2 origin standing in for the
  Reality "target" site (probes are spliced to it; Xray's REALITY
  server also handshakes with it).
- `benchtool target` — the traffic source / sink.
- `benchtool run` — the suite: 1 GiB single-flow download and upload,
  8 parallel 128 MiB downloads, 2000 × 64-byte echo round trips
  (p50 / p99), 300 sequential connection setups (SOCKS5 CONNECT →
  first echoed byte), then 500 concurrent idle connections held open
  while the script samples both processes' RSS.
- `run.sh` additionally reports the CPU seconds each proxy process
  burned over the whole suite. The byte volume is identical across
  runs, so CPU seconds compare directly as "cost per gigabyte".

Everything binds `127.0.0.1`. Keys are generated per run in a temp
directory that is deleted on exit.

## Usage

```bash
# Veil (built from ./core), Reality transport
tools/bench/run.sh veil

# Other transports / forced cipher
TRANSPORT=quic tools/bench/run.sh veil
TRANSPORT=wss  tools/bench/run.sh veil
VEIL_CIPHER=chacha tools/bench/run.sh veil

# A specific veil binary (e.g. an older release for A/B)
VEIL_BIN=/path/to/veil tools/bench/run.sh veil

# Xray — build it from source and point XRAY_BIN at it
GOBIN=$PWD/bin go install github.com/xtls/xray-core/main@latest && mv bin/main bin/xray
XRAY_BIN=$PWD/bin/xray tools/bench/run.sh xray

# Single-flow throughput through a 50 ms RTT relay
RTT_MS=50 tools/bench/run.sh veil
RTT_MS=50 XRAY_BIN=$PWD/bin/xray tools/bench/run.sh xray
```

Requirements: Go ≥ 1.25, Linux (`/proc` is used for CPU/RSS),
`awk`, `getconf`.

## Caveats

- **Loopback is CPU-bound, not network-bound.** Client, server,
  load generator and target share the same cores, so the numbers
  measure efficiency (bytes per CPU cycle), not what a real link
  delivers. Run on an idle machine and repeat; single runs vary by
  ±10 %.
- **The delay relay is not netem.** It buffers generously and has no
  TCP congestion control of its own, so it rewards proxies without
  application-level flow control (Xray's upload number through it is
  higher than any real 100 ms link would allow). It is meant to show
  whether Veil's per-stream flow-control window auto-tunes to the
  path's bandwidth-delay product — which it now does.
- RSS after the suite includes heap the Go runtime has not returned to
  the OS yet; it is an upper bound on steady-state memory.
