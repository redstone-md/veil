# Veil server — Docker Compose

This directory contains a minimal recipe for running a Veil server
in a container, suitable for a single-host VPS deployment.

## Quick start

```bash
# 1. Prepare configuration files
cp server.example.yaml server.yaml
cp authorized_keys.example authorized_keys

# 2. Start the server (builds the image on first run)
docker compose up -d
docker compose logs -f veil

# 3. Read the server's public key (give this to clients along with
#    the host:port the server is reachable at)
docker compose exec veil cat /var/lib/veil/server.key | sed -n '2p'
```

## Kernel

Load the `tcp_bbr` module on the host and keep it across reboots:

```bash
sudo modprobe tcp_bbr
echo tcp_bbr | sudo tee /etc/modules-load.d/bbr.conf
```

The server then runs BBR on its TCP connections, whatever the
container's default; without it a lossy path holds a session far
below the line. `docker compose logs veil` shows the algorithm on the
`listening` line.

## Adding clients

1. On a client machine, run `veil connect --config client.yaml` once;
   it generates a fresh keypair and prints the client public key on
   the first log line.
2. Append that public key as a single line to `authorized_keys` in
   this directory.
3. Reload the server: `docker compose restart veil`.

(Phase 2 will replace the manual restart with a runtime reload signal.)

## One server with the panel

To manage this server's users in a web console instead of
`authorized_keys`, run the panel inside the server with
`compose.panel.yml`. In `server.yaml`, replace `authorized_keys_path`
with `public_host`, the address clients reach this host at; the panel
puts it in users' links. The user database and the panel's files are
kept in `veil-state` next to the server key. Create the admin login,
then start the server:

```bash
docker compose -f compose.yml -f compose.panel.yml run --rm veil panel admin create --username admin
docker compose -f compose.yml -f compose.panel.yml up -d veil
```

The console is published on the host's loopback only, on
`VEIL_UI_PORT` (8080 by default). Reach it through an SSH tunnel and
open `http://localhost:8080/`:

```bash
ssh -N -L 8080:127.0.0.1:8080 youruser@your-host
```

If `server.yaml` already names a `user_db_path`, keep it: the users in
it move into the panel on its first start, as long as the panel has
none of its own. Their apps keep working, but the panel holds only their
public keys: reset a user's key in the console before handing out a new
link. Keys in `authorized_keys` do not move; add those users in the
console. To let other servers join this panel later, publish
port 8443 as the comment in `compose.panel.yml` shows.

## Panel on its own host

The same image runs the Veil panel, which keeps users and quotas for
any number of nodes (see `docs/INSTALL.md`, steps 2b and 2d). The
`panel` service is off by default. First replace the placeholder
`https://panel.example.net:8443` in its `command` in `compose.yml` with
the URL nodes will reach the panel at, since every join token carries
it. Then enable the profile, create the admin login and start it:

```bash
docker compose --profile panel run --rm panel panel admin create --username admin
docker compose --profile panel up -d panel
docker compose logs panel
```

The image runs as a non-root user, so the panel listens on 8443 inside
the container, published on the host as `VEIL_PANEL_PORT` (8443 by
default); a URL without a port needs `VEIL_PANEL_PORT=443`. With no
certificate options the panel makes a self-signed certificate and logs
its `pin_sha256`; join tokens carry the pin, so nodes trust it as is.
Its database and keys live in the `panel-state` volume, which you
should back up like `veil-state`.

To join the server in this directory to a panel, add
`user_db_path: /var/lib/veil/users.db`,
`panel_credential_path: /var/lib/veil/panel.json` and `public_host`,
the address clients reach this host at, to `server.yaml`. The panel
puts that host in users' links; behind Docker's NAT it cannot learn it
from the connection, and without it the panel cannot issue links for
this node. Then start it once with the token from the panel's Add node
dialog:

```bash
VEIL_JOIN_TOKEN='vjt1.…' docker compose up -d veil
```

The node saves its credential in `veil-state`. On later starts it
keeps that credential, so it does not matter whether the variable is
still set. A node removed in the panel comes back when you add it
again and restart it with the new token in `VEIL_JOIN_TOKEN`.

## Image source

The image is built from the repository root using
`deploy/docker/Dockerfile`. To target a specific version, build
manually:

```bash
docker build \
  --build-arg VERSION=v0.2.0-rc1 \
  --build-arg COMMIT=$(git rev-parse --short HEAD) \
  --build-arg DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
  -t veil:local \
  -f deploy/docker/Dockerfile \
  ../..
```

## Storage

The `veil-state` Docker volume holds the server's long-term Noise
static keypair and, once the server runs or joins a panel, its user
database and panel credential; with `compose.panel.yml` it also holds
the panel's database, `panel.key`, `panel-tls.key` and the panel's
snapshots in `backups/`. **Back this up** before you destroy the
volume; if the server keypair changes, every client must update its
`server_static_key_b64` entry, and without `panel.key` the panel cannot
issue links for its users.

## Ports

By default the container exposes UDP/18443. Override on the host with:

```bash
VEIL_PORT=443 docker compose up -d
```

(Binding to ports below 1024 may require additional capabilities
depending on your Docker runtime.)
