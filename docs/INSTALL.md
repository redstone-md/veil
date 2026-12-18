# Installing Veil

This guide walks through bringing up a Veil server end-to-end on a
single VPS, registering a client, and connecting through a local
SOCKS5 proxy. The flow targets the **CLI** path; the GUI installer
(option C below) does steps 1 and 2 for you over SSH.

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

### Option B — Docker (server and panel)

The pre-built image runs the server, or the panel from step 2b.
Clients must still install a `veil` binary locally.

```bash
cd veil/deploy/docker
cp server.example.yaml server.yaml          # edit if needed
cp authorized_keys.example authorized_keys  # legacy file path; new
                                            # deployments use the
                                            # SQLite store instead
docker compose up -d
docker compose logs -f veil
```

(See `deploy/docker/README.md` for the full container recipe,
including the panel.)

### Option C — The Installer (server over SSH)

The desktop Installer's **VPS via SSH** flow sets up a Linux server
with systemd, signing in as root with a password. Before it signs in it
shows the server's host key type and fingerprint: compare them with
what `for f in /etc/ssh/ssh_host_*_key.pub; do ssh-keygen -lf "$f"; done`
lists on the server, and trust the key only if they match. The install then accepts that key alone. It
downloads the latest release for the server's architecture, checks it
against the release's `checksums.txt`, installs it in `/opt/veil/bin`, writes
`/etc/veil/server.yaml` and `veil.service`, applies the network tuning
from [PERFORMANCE.md](PERFORMANCE.md) and starts the service, reporting
each step. Reality listens on TCP 443 and QUIC on UDP 443; WSS takes TCP
443 when Reality is off and 2053 beside it. With a domain and an email,
WSS gets a Let's Encrypt certificate, which needs port 80 open. The
**Run the panel on this server** option starts the server with
`--panel` as in step 2b, with its console on the server's loopback.
Then add users as in step 3, or in the panel.

---

## 2. First-run server setup

### 2a. Pick a transport mix

Veil's server can listen on several wire-level transports
simultaneously. A reasonable starter mix is QUIC for fast clients
and Reality for clients on networks where active TLS probing is a
concern. Add WSS as a fall-back if you want to handle networks
that strip UDP.

Clients try the transports in the order `server.yaml` lists them, and
the share links the panel issues keep that order. The first one starts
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
demand the first time `veil serve` or `veil user add` opens
`user_db_path`.

### 2b. Run a panel

A node can keep its users to itself, managed with `veil user` on the
server as in section 3, which is fine for a single server. Once you
run more than one, a panel keeps the users, their keys and quotas and
the list of nodes in one place. The panel is the same `veil` binary in
another role. Nodes connect out to it and pull user changes, so a node
opens no extra port and keeps serving its users on the last state it
received while the panel is down. Usage is added up across nodes, so a
50 GB quota is 50 GB in total. If you run a single node and prefer the
command line, skip this step and step 2d.

#### One server: the panel inside `veil serve`

On a single server, run the panel in the server's own process. Add
`public_host`, the host clients reach the server at, to `server.yaml`
(a transport's `domain` serves too):

```yaml
public_host: "vpn.example.net"
```

The user database and the panel credential default to `users.db` and
`panel.json` next to `static_key_path`; name them with `user_db_path`
and `panel_credential_path` to put them elsewhere. A server that admits
users from `authorized_keys_path` must also name `user_db_path`, since
keys in that file do not move to the panel.

Create the admin login, then start the server with `--panel`:

```bash
veil panel admin create --username admin
veil serve --config /etc/veil/server.yaml --panel
```

The panel listens on `--panel-listen` (`:8443` by default, so it does
not take 443 from Reality) at `https://<public_host>:8443`; set
`--panel-public-url` when it is reached at another address. The other
`veil panel serve` flags below exist here with a `panel-` prefix:
`--panel-db`, `--panel-secret`, `--panel-acme-email`,
`--panel-tls-cert`, `--panel-tls-key` and `--panel-ui-listen`, with the
same defaults and certificate rules, and so do `--panel-ui-url`,
`--panel-backup-dir` and `--panel-public-metrics`. If the panel has no
admin yet, the server logs the `veil panel admin create` command to
run.

On its first start the node joins its own panel without a join token:
it logs `joined the panel in this process`, saves its credential to
`panel_credential_path` and syncs with the panel over loopback like any
other node. Later starts reuse that credential, so the Nodes page lists
the server once. If the panel no longer knows the node (its database was
replaced, or the node was removed on the Nodes page), the next start
joins it again as a new node. On a panel with no users yet, the server's
own users move into it on that start, with their keys, quotas, usage,
expiry, notes and tags, on rolling 30-day traffic resets, with no device
limit and in the group the node joins. The panel holds only their public
keys, so until a user's key is reset in the panel their link answers
409 `no_private_key`; their apps keep connecting with the links they
have.
A panel that has users replaces the server's own, as in step 2d.

To grow into a fleet later, keep this server as it is and add the next
node from the panel's Nodes page as in step 2d; open the panel port in
the firewall so other nodes reach it. From the second node on the
console shows the node list and groups. In step 2c start this server
with `--panel` as above; step 2d is for the other nodes. `--panel` and
`--join` exclude each other.

#### Several servers: a panel on its own host

The panel is best run on a host of its own, since it needs an HTTPS
port and a node usually holds 443 for Reality. Create the admin login
first; the password is read from a prompt, or from
`VEIL_ADMIN_PASSWORD` when you script it, and the panel's state
directory is created root-only if it does not exist yet:

```bash
veil panel admin create --username admin
```

Then start the panel:

```bash
veil panel serve \
  --public-url https://panel.example.net \
  --acme-email ops@example.net
```

`--public-url` is the address nodes reach the panel at, and every join
token carries it. The database lives at `--db`
(`/var/lib/veil/panel.db` by default; a PostgreSQL URL for several
panels, see below). The key that encrypts users'
private keys at rest is created on first start at `--secret`
(`/var/lib/veil/panel.key`), and the panel listens on `--listen`
(`:443`). `veil panel admin passwd --username admin` changes the
password later.

The first admin is an owner. More admins can be added in the console
(Organization → Admins) or here with a role:

```bash
veil panel admin create --username noc --role operator
```

Roles are `owner`, `admin`, `operator`, `viewer` and `billing`; without
`--role` the first admin is an owner and later ones are admins. What
each role may do is listed under Organization → Roles and in
[ADR-0006](architecture/ADR-0006-panel-authorization.md).

Scripts use API tokens, made under Organization → API tokens with a
role or a list of permissions and sent as `Authorization: Bearer
vpt_…`. Fetch `/api/openapi.json` with your token for the full API
description (OpenAPI 3.1).

The panel picks its certificate in this order. With `--acme-email` and
a domain name in `--public-url` it gets one from Let's Encrypt, which
needs the domain to point at the host and port 80 to be reachable for
the challenge. With `--tls-cert` and `--tls-key` it serves your own
files. With neither it makes a self-signed certificate whose key is
kept next to the secret as `panel-tls.key`. It logs that key's
`pin_sha256` at startup, and join tokens carry the pin, so nodes trust
the panel without a certificate authority; only your browser warns.

By default the HTTPS port serves both the nodes and the web interface.
To keep the interface off the internet, give it a local plain-HTTP
address with `--ui-listen 127.0.0.1:8080`: the public port then answers
nodes only and returns 404 to anyone else. Reach the interface through
an SSH forward:

```bash
ssh -L 8080:127.0.0.1:8080 youruser@panel-host
# then open http://localhost:8080/
```

or publish it to a Tailscale tailnet with
`tailscale serve --bg --https=8443 http://127.0.0.1:8080` and open
`https://<machine>.<tailnet>.ts.net:8443/`. Copying a link uses a
browser API that works only over HTTPS or on `localhost`, so open the
plain-HTTP address through one of these and not by its IP.

A systemd unit for the panel, `/etc/systemd/system/veil-panel.service`:

```ini
[Unit]
Description=Veil panel
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/veil panel serve --public-url https://panel.example.net --acme-email ops@example.net
Restart=on-failure
StateDirectory=veil
StateDirectoryMode=0700

[Install]
WantedBy=multi-user.target
```

```bash
systemctl enable --now veil-panel
```

Nodes are organised in groups. A node and a user may each be in
several, a node serves the users of all of its groups, and a user's
`veil://` link carries every node of their groups, so the app can choose among them and fail over. Everything
starts in "Default". Apps remember a chosen group by its name, so
renaming a group moves the apps that chose it to Auto. Each user also
has a device limit (3 by default, changeable per user and in the Groups
page defaults); a device over it gets no traffic until the user removes
another from the app or the panel. Update the apps before you upgrade nodes to this version, since
an older app announces no device and a limited node refuses it, and
older apps cannot read a link with several nodes.

Sign in, add your users on the Users page, and continue with step 2d
to join a node and start it with its join token.

#### Prometheus metrics

The panel serves Prometheus metrics at `/metrics` on the address that
serves the console: `--listen` without `--ui-listen`, else the
`--ui-listen` address only. `--public-metrics` adds `/metrics` to the
public address as well when the console is on `--ui-listen`. Every
scrape needs an API token holding `metrics:read`: create one under
Organization → API tokens with only that permission.

```yaml
scrape_configs:
  - job_name: veil-panel
    scheme: https            # http for a --ui-listen address
    metrics_path: /metrics
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/veil-panel.token
    static_configs:
      - targets: ["panel.example.net:443"]
```

A panel with a self-signed certificate needs `tls_config: { ca_file: ...
}` or `insecure_skip_verify: true` in the job. The series:

| Metric | Type | Labels |
|---|---|---|
| `veil_panel_users` | gauge | `status` |
| `veil_panel_nodes`, `veil_panel_nodes_online` | gauge | |
| `veil_panel_node_rate_bytes_per_second` | gauge | `node_id`, `node` |
| `veil_panel_node_month_bytes` | gauge | `node_id`, `node` |
| `veil_panel_bytes_total` | counter, kept across restarts | |
| `veil_panel_polls_total` | counter | |
| `veil_panel_sync_errors_total` | counter | `code` (HTTP status of a failed join or poll, 404 included) |
| `veil_panel_login_failures_total` | counter | |
| `veil_panel_build_info` | gauge, always 1 | `version`, `commit`, `goversion` |

The Go runtime (`go_*`) and process (`process_*`) series come with them.

#### Large deployments: PostgreSQL and several panels

A single panel on SQLite suits most fleets and needs nothing more. When
the panel must survive the loss of its host, run several panels on one
PostgreSQL database (13 or later) behind a load balancer. Give `--db` a
URL instead of a path, or set `VEIL_PANEL_DB`, which keeps the password
out of the process list:

```bash
export VEIL_PANEL_DB='postgres://veil:secret@db.example.net:5432/veil?sslmode=verify-full'
veil panel admin create --username admin
veil panel serve --public-url https://panel.example.net --tls-cert /etc/veil/panel.crt --tls-key /etc/veil/panel.key.pem
```

The URL takes the usual PostgreSQL parameters (`sslmode`,
`sslrootcert`, `connect_timeout`, ...), and the `PGPASSWORD` and
`~/.pgpass` conventions work as well. The first panel to start creates
the schema; panels starting together take turns. Each panel opens at
most 20 connections.

Every panel must have the same `--secret` file (`panel.key`): it
decrypts the users' keys stored in the database. They must also present
the same certificate to nodes: use `--tls-cert`/`--tls-key` with one
certificate, or copy `panel-tls.key` to each panel when they use the
self-signed one, since nodes pin its key. `--public-url` names the load
balancer.

The load balancer needs no sticky sessions: sign-in sessions are stored
in the database, so any panel accepts one another opened. Health-check
each panel's port, or `GET /api/me`, which answers 401 without a
session. Point nodes and browsers at the balancer only.

One panel at a time leads and runs the background work: the monthly
reset and expiry checks, usage roll-ups and pruning, the per-minute
throughput samples and the notification dispatcher. It holds a
PostgreSQL advisory lock; when it stops, another panel takes over within
about 5 seconds, and when its host vanishes without closing the
connection, within about 15 seconds (PostgreSQL 14 and later) or 20
(13). The panels log `panel leads` and `panel lost leadership`. Everything else is served
by every panel alike. Some things stay per panel: the sign-in rate
limit counts attempts each panel saw, the overview's two-minute
throughput chart is sampled by each panel from the shared node data,
and `/metrics` counters (sync requests, sign-in failures) count the
requests that panel served, so scrape every panel and sum them.

The leading panel takes the scheduled snapshots described under
[Backups](#backups), into `--backup-dir` (`backups/` beside `--secret`
by default). Each panel lists and serves its own directory, so give
every panel the same shared `--backup-dir`. `pg_dump` works as well,
alongside `panel.key`:

```bash
pg_dump --format=custom --file=veil-panel.dump "$VEIL_PANEL_DB"
```

To move an existing panel to PostgreSQL, stop it, create an empty
database and copy everything into it, then start the panels on the URL:

```bash
systemctl stop veil-panel
veil panel migrate-db --from /var/lib/veil/panel.db \
  --to 'postgres://veil:secret@db.example.net:5432/veil?sslmode=verify-full'
```

`migrate-db` reads the SQLite file as it is: it locks the file, so it
refuses while a panel runs on it, and neither migrates nor changes it.
A file at another schema version is refused; start this version's
panel on it once first. It then copies every table (users with their
sealed keys, nodes, groups, workspaces, devices, node profiles and
commands, join and API tokens, admins with their sessions and sign-in
factors, usage history, the audit log, notification channels and
settings) in one transaction, and commits only when every table's row
count matches. It refuses a target that already holds admins, users or
nodes, and one a panel is running on: it holds the database's leader lock
from before it migrates the schema until the copy ends, so no panel starts
leading meanwhile. Keep the SQLite file until the panels run on
PostgreSQL. Schema versions are numbered separately for each database
kind, so the version in a PostgreSQL database's `migrations` table does
not match the SQLite one.

### 2c. Start the server

A node that joins a panel starts with its join token instead: run the
command in step 2d, not this one. A single server running its own panel
adds `--panel` (step 2b).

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

### 2d. Join a node to the panel

On the panel's Nodes page, choose **Add node** and give the node a
name. The panel shows a join command with a token that works once and
expires after 24 hours. The node keeps its users in `user_db_path` and
its panel credential in `panel_credential_path`, so add both to
`server.yaml`; `public_host` is optional and names the host the
panel's links point clients at when a transport listens on a wildcard
address such as `0.0.0.0:443`:

```yaml
user_db_path:          "/var/lib/veil/users.db"
panel_credential_path: "/var/lib/veil/panel.json"
public_host:           "vpn.example.net"
```

Then start the node with the token:

```bash
veil serve --config /etc/veil/server.yaml --join 'vjt1.…'
```

On its first start the node trades the token for a credential, saves
it to `panel_credential_path` and logs `joined panel`. From then on it
syncs with the panel every few seconds, and the node appears as online
on the Nodes page. Later starts use the saved credential and hold the
token in reserve, so a unit that keeps a spent token in its
environment still restarts cleanly. `veil serve` also reads the token
from `VEIL_JOIN_TOKEN`, and that is the way to hand it to a systemd
unit: the token is a secret
until it is used, and both the unit file and a process's command line
are readable by every local user. Put `VEIL_JOIN_TOKEN=vjt1.…` in a
root-only file such as `/etc/veil/join.env` (mode 0600) and add
`EnvironmentFile=/etc/veil/join.env` to the unit, leaving `ExecStart`
as it is. Containers take the same variable.

The first sync replaces the node's own users with the panel's. A node
you ran on its own before keeps none of its users: add them in the
panel, which gives each a new key, and hand out the new links. From
then on the panel is the only place users change: `veil user`
commands that add, edit or remove users refuse to run on the node and
say so. The panel issues each user's `veil://` link for the node you
pick, with a QR code for phones.

Removing a node on the Nodes page revokes its credential. The node
keeps serving the users it has, gets no more changes, and logs `this
node was removed from the panel` at error level on every poll. To
bring it back, add it again and restart it with the new token, for a
unit by replacing the token in `/etc/veil/join.env`: when the panel
refuses the saved credential, the node joins with the token it was
started with. A token from a different panel, one with another URL or
certificate pin, moves the node there at its next start, and if that
join fails the node stays on the panel it has. A move drops the old
panel's users at once, so the node admits no one until the new panel
answers. Either way the first sync after joining is a full copy of the
new panel's users.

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

On a node joined to a panel, add the user in the panel instead: it
issues the user's link and QR code, and this step and the next are
done for you. On a standalone node, from the server:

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

On nodes joined to a panel, the panel counts quotas instead: it adds
up a user's traffic across all nodes and resets it by the user's reset
strategy, the first of each month (UTC) unless set otherwise under
Settings or on the user (day, week, 30 days after the period began, or
never).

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

#### What the panel backs up on its own

A panel takes a snapshot of its database once a day and keeps the
newest 7, with no setup. Snapshots go to `backups/` next to the
database (`/var/lib/veil/backups/`; on PostgreSQL next to `--secret`),
or to `--backup-dir` (`--panel-backup-dir` under `veil serve --panel`). Each one is
`veil-panel-<UTC time>.tar.gz`: a consistent copy of the database
taken while the panel runs, with a manifest (schema version, panel
version, time). A snapshot is written to a temporary file and renamed
when complete, and is skipped when the disk lacks room for it.

An owner changes the schedule (on or off, every 6 hours to weekly, how
many to keep), takes a snapshot at once, downloads or deletes one under
Settings → Backups. A failed scheduled snapshot is logged, shown on that
card and sent as the `backup.failed` notification; the panel tries again
an hour later.

On PostgreSQL the leading panel takes the snapshots, each the same
archive holding a SQLite copy of the database; several panels should
share one `--backup-dir`. `veil panel backup --db postgres://... --out
panel.tar.gz` takes one by hand.

#### What to copy off the host

Snapshots on the panel's own disk do not survive the loss of that disk.
Copy them elsewhere regularly (rsync, restic, your provider's object
storage), together with these files, which no snapshot holds:

- `panel.key` — the key that seals users' private keys in the
  database. **Without it a restored panel cannot issue links for its
  users.** Copy it once, somewhere other than the snapshots.
- `panel-tls.key` — with a self-signed certificate: nodes pin its key
  and refuse a panel that presents another.

A one-off snapshot can carry the key, for moving a panel to a new host:

```bash
veil panel backup --db /var/lib/veil/panel.db --out panel-move.tar.gz.age \
  --encrypt --include-key
```

`--include-key` prints a warning: anyone holding that file can unseal
every user key. `--encrypt` protects the archive with a passphrase
(prompted twice, or `VEIL_BACKUP_PASSPHRASE`; at least 12 characters)
using [age](https://age-encryption.org), so `age -d` also opens it.

On a node, back up `/var/lib/veil/`:

- `server.key` — the long-term Noise XK static keypair. **Lose
  this and every client must update its `server_static_key_b64`.**
- `users.db` with `users.db-wal` and `users.db-shm` — the SQLite user
  store of a node without a panel.
- `panel.json` — on a joined node, its credential for the panel.
- `node-state.json` — beside `panel.json`: the node profile the panel
  assigned, whether the node drains, and command results the panel has
  not read yet. The node rebuilds it from the panel if it is lost.

#### Restoring the panel

```bash
systemctl stop veil-panel          # or veil, for veil serve --panel
veil panel restore --db /var/lib/veil/panel.db \
  --from /var/lib/veil/backups/veil-panel-20261216T031500Z.tar.gz --force
systemctl start veil-panel
```

`restore` refuses while a running panel holds the database, and holds
its lock until it is done, so no panel can start in between. It checks
the snapshot first (format, schema version, `PRAGMA integrity_check`)
and brings one from an older release to this version's schema, then
keeps a copy of the replaced database as `panel.db.<time>.bak` and
copies the snapshot into the database file in place with SQLite's backup
API, which leaves the database as it was if the copy fails. The disk
needs room for the staged snapshot, the `.bak` and the database.
`--force` is needed to replace an existing database; on a new host
without one it is not, and a restore that fails there leaves an empty
database behind. A snapshot from a newer release is refused until veil
is updated. An encrypted snapshot asks for its
passphrase. A snapshot holding the key writes it to `--secret`
(`/var/lib/veil/panel.key`) when no key is there; a different key there
is replaced only with `--force` and kept as `.bak`. Otherwise put the
`panel.key` the snapshot was taken with in place before starting.

To restore into PostgreSQL, give `--db` its URL. Stop every panel
first: the restore checks that no panel leads before it touches the
database and holds the lock until it is done. An empty database is
filled; one that holds a panel is replaced only with `--force`, after a
snapshot of it is kept beside the key as `panel-postgres.<time>.bak`,
which restores like any snapshot. The copy is one transaction, so a
failed restore leaves the database and the key as they were.

### Updating

```bash
git pull
go build -o /usr/local/bin/veil ./cmd/veil
systemctl restart veil         # on a panel host: systemctl restart veil-panel
```

A host set up by the installer keeps the binary in `/opt/veil/bin/veil`,
linked from `/usr/local/bin/veil`; build into that file there. To
install a release instead, run `veil update apply --cosign`, which checks
the release's checksum and Sigstore signature and installs only a newer
release (`--force` otherwise), then restart the service. A joined node
also takes **Update** from the panel, below.

### Managing nodes from the panel

A joined node takes a profile and commands from its panel with its
polls; nothing on the node listens for the panel. Everything here needs
the `nodes:manage` permission (owners, admins and operators).

- **Profiles** (Nodes → Profiles) set a node's transports, listen
  ports, Reality target, WSS path and deny lists. A node with a profile
  merges it over its YAML in memory; the YAML file is not changed. The
  node closes its listeners and their sessions, binds the new ones and
  reports the profile as applied. A profile whose listeners do not bind,
  for example on a port another program holds, is reported as failed
  with the error and the node goes back to its YAML listeners. A
  profile's Reality target must be a public address: the node refuses
  one whose target resolves into a private or local network, and checks
  every connection it splices again. Removing the profile from a node
  brings its YAML transports back.
- **Restart** re-executes the `veil` binary with the same arguments and
  environment, keeping its PID, so it works under systemd, in Docker and
  when started by hand. No unit change is needed; keep
  `Restart=on-failure` so a crash still restarts the service.
- **Update** installs the latest release over the running binary when it
  is newer than the one running, after checking it against the release's
  `checksums.txt` and its Sigstore signature by Veil's release workflow,
  then restarts. The service must be able to write the binary's
  directory: the installer's unit keeps the binary in `/opt/veil/bin`,
  linked from `/usr/local/bin`, and lists that directory in
  `ReadWritePaths`. The node needs HTTPS to api.github.com and GitHub's
  release downloads (github.com and the githubusercontent.com hosts it
  redirects to) and to tuf-repo-cdn.sigstore.dev, and caches Sigstore's trusted root in
  `sigstore/` beside its panel credential (`/var/lib/veil/sigstore`).
  A container node never advertises `update`, so the panel answers the
  command as unsupported: pull a new image instead.
- **Logs** returns the newest lines of the node's log from memory (up to
  2000 lines and 64 KiB). Join tokens, credentials (the value of any key
  ending in `secret`, `token` or `password`), destinations and every
  client address are redacted.
- **Drain** stops the node from accepting new connections while sessions
  in progress carry on, and the panel stops handing the node out to
  clients. **Undrain** resumes. Draining survives restarts.

Nodes on an older release ignore profiles and commands; update them
first. Restart and update are not offered on Windows. The details of
the exchange are in [design/panel/sync.md](design/panel/sync.md).

### Workspaces for resellers and teams

One panel can serve several tenants. Each workspace has its own users,
groups and admins; the nodes are shared, and a node can serve groups of
several workspaces. A panel starts with one workspace, Default, which
holds everything and stays out of sight.

1. As an owner, open Organization → Workspaces and create a workspace,
   for example "Acme". Set the limits it needs; an empty field is no
   limit:
   - **Users**: past it, new users are refused.
   - **Traffic per month**: the workspace's users together, per UTC
     month. Past it the workspace cannot add users; existing users keep
     working within their own limits.
   - **Devices per user**: caps each user's device limit.
   - **Groups**: how many groups the workspace may have.
2. Pick All workspaces → Acme in the sidebar, then create a group in
   Acme under Users → Groups and add the nodes that should serve it on
   the node's Groups field.
3. Under Organization → Admins, add the reseller's admin with access
   "Chosen workspaces" and a role in Acme (Admin lets them add their own
   staff). They sign in to the same panel and see only Acme's users,
   groups, usage, audit log and the nodes their groups use. They cannot
   change nodes, panel settings or other workspaces.

API tokens act for the admin who made them, so a reseller's token sees
only their workspace. A panel-wide script can narrow any list with
`?workspace=<id>` and create a user in a workspace with `"workspace"` in
the body. The model and its limits are in
[ADR-0009](architecture/ADR-0009-panel-workspaces.md).

### Two-step verification, passkeys and single sign-on

Passwords keep working on their own; everything below is optional.

**Two-step verification.** Open Account in the sidebar footer. Under
Two-step verification choose Set up, scan the QR code with an
authenticator app (Google Authenticator, 1Password, Aegis…), enter a
code, and store the ten recovery codes it shows once: each signs in
once when the phone is lost. An owner can require it of every admin
under Settings → Sign-in; admins who sign in with only a password are
then asked to set it up before they can do anything else. An owner who
loses their phone and codes asks another owner for Admins → Reset
two-step verification, or runs `veil panel admin reset-2fa` on the
server (below).

**Passkeys.** Account → Add a passkey stores one in the device, the
password manager or a security key; it signs in on its own and also
works as the second step. Browsers allow passkeys only on `https://`
with a domain name, or on `http://localhost` through an SSH forward;
a console opened by IP address does not offer them. Passkeys belong to
the console URL. When a reverse proxy serves the console, tell the
panel its address with `--ui-url https://admin.example.net`
(`--panel-ui-url` for `veil serve --panel`); otherwise it uses the UI
listener (`http://localhost:<port>`) or `--public-url`.

**Single sign-on (OpenID Connect).** Under Settings → Sign-in, copy the
Redirect URL (`<console URL>/api/auth/oidc/callback`), register a
confidential client with it at the provider, then fill in the issuer,
client ID and secret and switch it on. The panel checks the issuer
before it saves. Each admin links their provider account under Account,
or turn on "Create an admin on first sign-in" with role rules such as
`veil-admins: admin` and `support-eu: operator @ <workspace ID>`.

| Provider | Issuer URL | Notes |
|---|---|---|
| Keycloak | `https://id.example.net/realms/<realm>` | Client authentication on; add a "Group Membership" mapper named `groups` with "Full group path" off, then set Groups claim to `groups`. |
| Authentik | `https://auth.example.net/application/o/<slug>/` | OAuth2/OpenID provider, confidential; the `profile` scope includes `groups`. |
| Google | `https://accounts.google.com` | OAuth client of type "Web application"; set Username claim to `email` and Allowed email domains to your Workspace domain. Google sends no groups. |

Set Extra scopes to `email profile` (add `groups` where the provider
needs it). Sign-ins through the provider skip the panel's own second
step: require one at the provider.

**Turning passwords off.** Settings → Sign-in → Allow password sign-in
can be switched off once an owner has a passkey or a linked provider
account. If that way in is lost, on the panel host:

```bash
veil panel admin allow-password-login --db /var/lib/veil/panel.db
veil panel admin reset-2fa --db /var/lib/veil/panel.db --username admin
```

The first turns password sign-in back on; the second removes an
admin's authenticator app, recovery codes and passkeys and signs them
out. With PostgreSQL, pass its URL as `--db`. The design is in
[ADR-0010](architecture/ADR-0010-panel-sign-in-methods.md).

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

- Registering clients from the GUI installer, which stops after
  step 2.
- Automatic ACME (Let's Encrypt) certificate provisioning for WSS.
- iOS / Android client apps.

These land in subsequent phases. See the [PRD roadmap](../PRD.md#18-roadmap)
for the order.
