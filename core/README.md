# veil/core

The Veil protocol core: a single Go binary that acts as server,
client, panel, and CLI.

This is the implementation of the [Veil Wire Protocol v1](../docs/PROTOCOL.md).

## Layout

```
cmd/veil/                 main entry point
internal/
  config/                 config file parsing and validation
  crypto/                 Noise XK handshake, keys, hardware-AES detection
  frame/                  VWP/1 frame codec (allocation-free Parse/PutHeader)
  session/                handshake + cipher negotiation, SecureChannel
                          (group-commit writes, in-place AEAD), multiplexed
                          streams, flow control + RTT auto-tuning, keep-alive
  bufpool/                allocation-free power-of-two buffer pool
  relay/                  stream <-> net.Conn splice (no idle buffers, writev)
  forward/                server side: accept streams, dial upstream, accounting
  proxy/                  client side: SOCKS5 CONNECT / UDP ASSOCIATE
  client/                 reconnecting client, live metrics, event stream
  mobile/                 tun2socks bridges (Android fd, iOS callbacks, Wintun)
                          with an in-process session dialer
  transport/              transport adapters (QUIC, TLS-Reality, WSS, MASQUE)
  dpi/                    SNI pool, decoy engine, mimicry profiles, uTLS
  auth/                   authorized_keys (hot-reloaded) and user-store backends
  panel/                  the panel: operator API, node sync, embedded web UI
  panelsync/              join token and sync types shared by panel and node
  nodesync/               node side of the sync: join, poll, apply users
  users/                  user CRUD, quota, persistence
  update/                 self-update with signature verification
  diag/                   VEIL_PPROF_ADDR / VEIL_LOG_LEVEL
pkg/cgo/                  C-API exposed as a shared library (libveil)
pkg/vtransport/           public Reality transport facade
```

`internal/` packages are not importable outside the module by Go's
visibility rules; this is intentional. Stable APIs for third-party
consumers live in `pkg/cgo/` and the language SDKs under `../sdks/`.

## Build

```
go build -o ../bin/veil ./cmd/veil
```

## Test

```
go test ./...
go test -race ./internal/session/ ./internal/relay/
```

## Benchmark

```
# in-process session micro-benchmarks (throughput, allocs/op)
go test -run '^$' -bench Session -benchmem ./internal/session/

# end-to-end, optionally against Xray — see ../tools/bench/README.md
../tools/bench/run.sh veil
```

See [docs/PERFORMANCE.md](../docs/PERFORMANCE.md) for results and
tuning.

## Status

Alpha. See the project [README](../README.md) for milestone tracking.
