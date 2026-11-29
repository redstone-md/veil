#!/usr/bin/env bash
# Veil VPN — reproducible loopback benchmark (see tools/bench/README.md).
#
#   tools/bench/run.sh veil            # Veil, Reality transport
#   tools/bench/run.sh xray            # Xray VLESS + REALITY + Vision (needs XRAY_BIN)
#   TRANSPORT=quic tools/bench/run.sh veil
#   RTT_MS=50 tools/bench/run.sh veil  # single-flow test through a 50 ms RTT relay
#
# Environment:
#   VEIL_BIN   veil binary to test (default: built from ./core)
#   XRAY_BIN   xray binary (required for "xray")
#   TRANSPORT  reality | quic | wss   (Veil only, default reality)
#   RTT_MS     if set, insert a userspace delay relay and run only the
#              single-flow download/upload test
#   VEIL_CIPHER chacha | aes  force the transport cipher (default: auto)
#
# Everything binds 127.0.0.1; keys are generated per run in a temp dir
# that is removed on exit.
set -euo pipefail

MODE=${1:?usage: run.sh veil|xray}
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
WORK=$(mktemp -d)
PIDS=()
cleanup() { for p in "${PIDS[@]}"; do kill "$p" 2>/dev/null || true; done; wait 2>/dev/null || true; rm -rf "$WORK"; }
trap cleanup EXIT

BT=$WORK/benchtool
(cd "$HERE/benchtool" && go build -o "$BT" .)
if [ "$MODE" = veil ] && [ -z "${VEIL_BIN:-}" ]; then
  (cd "$ROOT/core" && go build -o "$WORK/veil" ./cmd/veil)
  VEIL_BIN=$WORK/veil
fi

bg() { "$@" >>"$WORK/bg.log" 2>&1 & PIDS+=($!); }
bg "$BT" dest 127.0.0.1:18443
bg "$BT" target 127.0.0.1:19000
sleep 0.5

case $MODE in
veil)
  SPUB=$("$BT" keygen "$WORK/server.key")
  CPUB=$("$BT" keygen "$WORK/client.key")
  echo "$CPUB" >"$WORK/authorized_keys"
  case ${TRANSPORT:-reality} in
  reality)
    SRV_T=$'  - type: reality\n    listen: "127.0.0.1:19443"\n    target_sni: "bench.local"\n    target_addr: "127.0.0.1:18443"'
    CLI_T=$'  - type: reality\n    addr: "127.0.0.1:PORT"\n    sni: "bench.local"' ;;
  quic)
    SRV_T=$'  - type: quic\n    listen: "127.0.0.1:19443"'
    CLI_T=$'  - type: quic\n    addr: "127.0.0.1:PORT"' ;;
  wss)
    SRV_T=$'  - type: wss\n    listen: "127.0.0.1:19443"\n    path: "/ws"'
    CLI_T=$'  - type: wss\n    addr: "127.0.0.1:PORT"\n    sni: "localhost"\n    path: "/ws"' ;;
  *) echo "unknown TRANSPORT" >&2; exit 2 ;;
  esac
  printf 'transports:\n%s\nstatic_key_path: "%s"\nauthorized_keys_path: "%s"\n' \
    "$SRV_T" "$WORK/server.key" "$WORK/authorized_keys" >"$WORK/server.yaml"
  SRV_PORT=19443
  ;;
xray)
  : "${XRAY_BIN:?set XRAY_BIN to an xray binary}"
  KEYS=$("$XRAY_BIN" x25519)
  PRIV=$(echo "$KEYS" | awk -F': ' '/^PrivateKey/{print $2}')
  PUB=$(echo "$KEYS" | awk -F': ' '/^(Password|PublicKey)/{print $2; exit}')
  UUID=$("$XRAY_BIN" uuid)
  cat >"$WORK/server.json" <<J
{"log":{"loglevel":"warning"},
 "inbounds":[{"listen":"127.0.0.1","port":19443,"protocol":"vless",
   "settings":{"clients":[{"id":"$UUID","flow":"xtls-rprx-vision"}],"decryption":"none"},
   "streamSettings":{"network":"tcp","security":"reality",
     "realitySettings":{"dest":"127.0.0.1:18443","serverNames":["bench.local"],"privateKey":"$PRIV","shortIds":[""]}}}],
 "outbounds":[{"protocol":"freedom"}]}
J
  SRV_PORT=19443
  ;;
*) echo "usage: run.sh veil|xray" >&2; exit 2 ;;
esac

# Optional delay relay between client and server.
CLIENT_PORT=$SRV_PORT
if [ -n "${RTT_MS:-}" ]; then
  bg "$BT" delay 127.0.0.1:19943 127.0.0.1:$SRV_PORT $((RTT_MS / 2))
  CLIENT_PORT=19943
fi

case $MODE in
veil)
  printf 'servers:\n%s\nserver_static_key_b64: "%s"\nstatic_key_path: "%s"\nsocks5_listen: "127.0.0.1:11080"\n' \
    "${CLI_T/PORT/$CLIENT_PORT}" "$SPUB" "$WORK/client.key" >"$WORK/client.yaml"
  "$VEIL_BIN" serve --config "$WORK/server.yaml" >"$WORK/server.log" 2>&1 & SRV=$!; PIDS+=($SRV)
  sleep 0.5
  "$VEIL_BIN" connect --config "$WORK/client.yaml" >"$WORK/client.log" 2>&1 & CLI=$!; PIDS+=($CLI)
  ;;
xray)
  cat >"$WORK/client.json" <<J
{"log":{"loglevel":"warning"},
 "inbounds":[{"listen":"127.0.0.1","port":11080,"protocol":"socks","settings":{"udp":false}}],
 "outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"127.0.0.1","port":$CLIENT_PORT,
   "users":[{"id":"$UUID","flow":"xtls-rprx-vision","encryption":"none"}]}]},
   "streamSettings":{"network":"tcp","security":"reality",
     "realitySettings":{"serverName":"bench.local","fingerprint":"chrome","publicKey":"$PUB","shortId":""}}}]}
J
  "$XRAY_BIN" run -c "$WORK/server.json" >"$WORK/server.log" 2>&1 & SRV=$!; PIDS+=($SRV)
  "$XRAY_BIN" run -c "$WORK/client.json" >"$WORK/client.log" 2>&1 & CLI=$!; PIDS+=($CLI)
  ;;
esac
sleep 1

if [ -n "${RTT_MS:-}" ]; then
  echo "== $MODE ${TRANSPORT:-reality} RTT=${RTT_MS}ms"
  "$BT" single 127.0.0.1:11080 127.0.0.1:19000 $((256 << 20))
  exit 0
fi

cpu() { awk '{print $14+$15}' "/proc/$1/stat"; }
rss() { awk '/VmRSS/{print $2}' "/proc/$1/status"; }
TICK=$(getconf CLK_TCK)
s0=$(cpu $SRV); c0=$(cpu $CLI)
HOLD_SIGNAL=$WORK/hold "$BT" run 127.0.0.1:11080 127.0.0.1:19000 >"$WORK/result.txt" 2>&1 & RUN=$!
while [ ! -f "$WORK/hold" ] && kill -0 $RUN 2>/dev/null; do sleep 0.2; done
sleep 1
IDLE_S=$(rss $SRV); IDLE_C=$(rss $CLI)
wait $RUN
s1=$(cpu $SRV); c1=$(cpu $CLI)
echo "== $MODE ${TRANSPORT:-reality}"
cat "$WORK/result.txt"
echo "idle500_rss_mib_server $((IDLE_S / 1024))"
echo "idle500_rss_mib_client $((IDLE_C / 1024))"
echo "cpu_seconds_server $(awk "BEGIN{printf \"%.2f\", ($s1-$s0)/$TICK}")"
echo "cpu_seconds_client $(awk "BEGIN{printf \"%.2f\", ($c1-$c0)/$TICK}")"
