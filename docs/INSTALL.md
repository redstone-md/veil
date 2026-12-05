# Installing Veil

This guide walks through bringing up a Veil server end-to-end on a
single VPS, registering a client, and connecting through a local
SOCKS5 proxy. The flow targets the **CLI** path; the GUI installer
arrives in a later phase.

The instructions assume a Linux server (Debian/Ubuntu/Alpine all
work) and any modern desktop OS for the client.

> **Status:** Veil is alpha software. The wire protocol, configuration
> formats, and CLI surface will change without notice until the v1.0
> release. Do not deploy Veil for anyone whose access matters until
> the v1.0 audit is complete.

---

## 1. Install the binary

### Option A — Build from source

```bash
git clone https://github.com/redstone-md/veil.git
cd veil/core
go build -o /usr/local/bin/veil ./cmd/veil
veil version
```

### Option B — Docker (server only)

The pre-built image runs the server side only. Clients must still
install a `veil` binary locally.

```bash
cd veil/deploy/docker
cp server.example.yaml server.yaml          # edit if needed
cp authorized_keys.example authorized_keys  # legacy file path; new
                                            # deployments use the
                                            # SQLite store instead
docker compose up -d
docker compose logs -f veil
```

(See `deploy/docker/README.md` for the full container recipe.)

---

## 2. First-run server setup

### 2a. Pick a transport mix

Veil's server can listen on several wire-level transports
simultaneously. A reasonable starter mix is QUIC for fast clients
and Reality for clients on networks where active TLS probing is a
concern. Add WSS as a fall-back if you want to handle networks
that strip UDP.

Clients try the transports in the order `server.yaml` lists them, and
the share links from `veil admin` keep that order. The first one starts
at once and each next one 250 ms later, or as soon as an attempt fails.
The first transport carries the session unless its handshake takes over
250 ms longer than the next one's. List Reality first: it is faster
than QUIC, and though its handshake takes one round trip more, it still
wins on paths with a round trip of up to about 250 ms.

A minimal `server.yaml` for a Reality-fronted server pointing at
`www.microsoft.com`:

```yaml
transports:
  - type: reality
    listen: "0.0.0.0:443"
    target_sni: "www.microsoft.com"
    target_addr: "www.microsoft.com:443"

static_key_path: "/var/lib/veil/server.key"
user_db_path:    "/var/lib/veil/users.db"
```

> **Choosing `target_sni`.** Pick a host that is reachable from
> *every* network your clients will run from. `www.cloudflare.com`
> is a common example but is blocked or DNS-poisoned in RU and CN;
> a probe in those locales lands on a dead splice and Reality looks
> broken. `www.microsoft.com`, `apple.com`, or
> `update.microsoft.com` are safer global defaults — they serve real
> Microsoft / Apple infrastructure that no censor blocks without
> visible collateral damage. The TLS-layer cover is identical
> either way.

The first time you run `veil serve`, a fresh static keypair is
generated at `static_key_path`. The user database is created on
demand the first time `veil user add` or `veil admin user-create`
runs against `user_db_path`.

### 2b. Create your admin login

```bash
veil admin user-create \
  --db /var/lib/veil/users.db \
  --username root
# (interactive password prompt)
```

### 2c. Start the server

```bash
veil serve --config /etc/veil/server.yaml
```

You should see:

```
INFO server static key ready public_key_b64=…
INFO user store opened path=/var/lib/veil/users.db active_users=0
INFO listening transport=reality addr=0.0.0.0:443
```

Copy the `public_key_b64` line — clients need it to authenticate
the server.

### 2d. Start the admin endpoint (optional)

The admin HTTP server is a separate process so you can put it on
its own systemd unit, behind a different network policy.

```bash
veil admin serve \
  --db /var/lib/veil/users.db \
  --addr 127.0.0.1:8444 \
  --server-config /etc/veil/server.yaml \
  --public-host your-vps-public-ip
```

`--server-config` and `--public-host` let the panel issue complete
`veil://` share links. The endpoint serves plain HTTP on `127.0.0.1`;
put it behind HTTPS before you open it in a browser. The copy
button relies on a browser API that only works over HTTPS or on
`localhost`.

If the VPS is on a Tailscale tailnet (HTTPS certificates enabled in
the tailnet's DNS settings), publish it to the tailnet only:

```bash
tailscale serve --bg --https=8443 http://127.0.0.1:8444
# then open https://<machine>.<tailnet>.ts.net:8443/
```

Port 443 is usually taken by the Reality transport, hence 8443.
Without Tailscale, use an SSH local-forward and browse to
`http://localhost:8444/`:

```bash
ssh -L 8444:127.0.0.1:8444 youruser@your-vps
```

The browser will challenge for HTTP Basic credentials — use the
admin login you created in step 2b.

---

## 3. Register a client

### 3a. On the client machine, get its public key

The client generates a keypair the first time it tries to connect.
You can also generate one offline by starting the client once with
a placeholder server entry — the first log line prints the public
key:

```
INFO client static key ready public_key_b64=BASE64STRINGHERE …
```

Save that base64 string.

### 3b. Add the client to the server's user store

From the server (or from the admin Web UI):

```bash
veil user add \
  --db /var/lib/veil/users.db \
  --name alice \
  --pubkey 'BASE64STRINGFROMTHECLIENT'
```

Optional knobs:

```bash
veil user set-quota   --db … --bytes 5368709120 <id>   # 5 GB / month
veil user set-expiry  --db … --at 2026-12-31T23:59:59Z <id>
veil user revoke      --db … <id>
veil user restore     --db … <id>
veil user list        --db …
```

### 3c. Generate a client-side YAML config

Either hand-write `client.yaml` or have the server emit one for you:

```bash
veil user show-config \
  --db /var/lib/veil/users.db \
  --server-pubkey "PUBLIC_KEY_FROM_STEP_2C" \
  --server-addr   "your-vps.example.com:443" \
  --transport     reality \
  --sni           "www.microsoft.com" \
  <user-id>
```

Paste the output into `client.yaml` on the client machine. A
`client.yaml` may list several entries under `servers:`; the client
tries them in that order, as described in step 2a, so put the one you
prefer first. A single entry pins the client to that transport.

### 3d. Connect

```bash
veil connect --config client.yaml
```

You should see:

```
INFO transport connected transport=reality remote=…
INFO session established
INFO socks5 listening addr=127.0.0.1:1080
```

Test it:

```bash
curl --proxy socks5h://127.0.0.1:1080 https://example.com
```

Configure your browser to use `socks5h://127.0.0.1:1080` as a SOCKS
proxy and you are done.

### 3e. Send some sites around the tunnel (optional)

Sites that block foreign visitors, such as Russian banks and
marketplaces, should see your own address rather than the server's. List
them in a `routing` block of `client.yaml`, and the SOCKS5 proxy opens
connections to them itself instead of sending them through the tunnel:

```yaml
routing:
  direct_domains: ["preset:ru", "example.org"]   # suffixes: example.org also covers www.example.org
  direct_cidrs: ["preset:ru", "203.0.113.0/24"]  # networks or single addresses
```

`preset:ru` stands for Russian domains and services in `direct_domains`
and for Russian IP networks in `direct_cidrs`. A domain target is matched
by its name only and is never resolved locally to check its address, so
a name outside `direct_domains` always goes through the tunnel. An
unknown preset or a malformed network stops the client at startup.

The block is local to your machine: `veil://` links never carry it, and
connecting with `--link` runs without one. It applies to the SOCKS5
proxy's TCP connections and UDP datagrams alike: one UDP association can
reach some destinations directly and the rest through the tunnel.

The Windows desktop app applies the same rules in TUN mode, where the
core sees only the address an application connects to. A connection to
a direct network opens directly at once. A TCP connection to a web port
(80, 443, 8080, 8443) waits up to 300 ms for its first bytes, and goes
direct when the TLS server name or HTTP `Host` they carry matches
`direct_domains`; anything unrecognised goes through the tunnel. Other
ports, and UDP, are routed by address only, without waiting. The
core binds each direct connection to the network interface with the best
default route outside the tunnel adapter, so no OS route is installed
for them. The Android and iOS apps route their TUN flows the same way,
in the core: Android protects each direct socket with
`VpnService.protect`, and iOS keeps the packet tunnel's own sockets out
of the tunnel.

---

## 4. Operating the server

### Quotas

Per-user monthly byte quotas reset 30 days after each user's
`quota_period_start`. Reset is lazy: it happens the next time
`veil user list` (or any other store-touching command) runs against
a user whose period has expired. (A scheduled flush is on the
Phase 4 roadmap.)

### Refusing destinations

Services that blacklist foreign IPs, such as Russian banks,
marketplaces and Gosuslugi, can flag the exit's address the first
time a user reaches them through it. Two lists at the top level of
`server.yaml` name what the server never dials: `deny_domains` holds
domain suffixes and `deny_cidrs` holds IP networks.

```yaml
deny_domains: ["preset:ru"]   # .ru, .su, .рф and big Russian services on other TLDs
deny_cidrs: ["preset:ru"]     # networks RIPE NCC has allocated to Russia
```

Domain entries are suffixes, so `ru` covers `sub.example.ru`, and
network entries are CIDRs or single addresses. You can mix your own
(`"example.com"`, `"203.0.113.0/24"`) with presets. A domain is
checked by name before the server looks it up. Networks are checked
on every address a name resolves to, and on every address the server
is about to connect to, so it never connects into a denied network,
whether the target is a raw IP or a name on any TLD. A name with even
one address in a denied network is refused, whatever its other
addresses. This check runs whether or not `allow_private_targets` is
on. An unknown preset or a malformed
network stops the server at startup. Both lists are empty by
default, which leaves every destination allowed.

A refused stream is closed straight away, so the user's app fails
fast instead of timing out, and the server logs `stream denied by
policy` at info level with the user and the matching rule, plus the
target when it is a name. Addresses, whether given as the target or
resolved from a name, are logged only at debug level (`denied stream
destination`). The policy also applies to sessions a bridge tunnels to this
server ([BRIDGES.md](BRIDGES.md)).

Presets in the lists also steer clients. The server sends the lists,
as written, in every handshake, and a current client dials the targets
of every preset it knows (`preset:ru`) itself from the user's own
address, whatever its own `routing` block or the desktop's "Russian
sites bypass the VPN" switch says; the switch shows as on and locked
while connected to such a server. Your own domains and networks are
only refused: a client never lets a server move other traffic out of
the tunnel. The refusal above still covers older clients. Because the lists travel in the handshake
they must stay under about 2.9 KB: name presets (`preset:ru`) rather
than pasting their entries, or the server refuses to start.

### Backups

Back up the entire `/var/lib/veil/` directory. It contains:

- `server.key` — the long-term Noise XK static keypair. **Lose
  this and every client must update its `server_static_key_b64`.**
- `users.db` — the SQLite user store and admin logins.
- `users.db-wal`, `users.db-shm` — SQLite WAL companions; back up
  alongside the main file.

### Updating

```bash
git pull
go build -o /usr/local/bin/veil ./cmd/veil
systemctl restart veil veil-admin
```

### Troubleshooting

- **`veil: user: --db path is required`** — pass `--db PATH` to the
  CLI subcommand. Subcommand-level flags do not inherit from parent
  commands in this version of `urfave/cli/v3`.
- **`reality transport: TargetSNI is required`** — the server config
  is missing `target_sni`. Reality can not splice probe traffic
  without a real origin to point them at.
- **`actively refused` from a freshly-started client** — the server
  bound the QUIC port but you are dialling its TCP port (or vice
  versa). UDP is the QUIC transport; TCP is WSS / Reality.
- **`unauthorized` in server logs** — the client's public key is
  not in the user store. Add it with `veil user add`.

---

## 5. What is not in this release

- The Tauri GUI installer that does steps 1–3 in a single window.
- Automatic ACME (Let's Encrypt) certificate provisioning for WSS.
- iOS / Android client apps.
- A mechanism for the server to push user revocations to the
  database without a process restart.

These land in subsequent phases. See the [PRD roadmap](../PRD.md#18-roadmap)
for the order.
