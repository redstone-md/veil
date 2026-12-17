# Panel sync protocol

Nodes reach their panel; the panel never connects to a node. Everything
the panel wants a node to do rides in the answer to a node's poll, and
what the node did comes back in its next poll. The Go types are in
`core/internal/panelsync`.

## Endpoints

| Path | Body | Answer |
|---|---|---|
| `POST /sync/v1/join` | `JoinRequest` (the join token's secret) | `JoinResponse` (node ID and secret); 410 for a used or expired token |
| `POST /sync/v1/poll` | `PollRequest` | `PollResponse`; 409 `SeqConflict` when the usage batch number is below what the panel accepted |

Polls carry `Authorization: Bearer <node_id>.<node_secret>`. Anyone
without a valid credential or token gets an empty 404, as for an unknown
path. The node polls every `poll_after_s` seconds (5) and backs off from
5 to 60 seconds on failures.

## Versions

Both sides ignore fields they do not know, so every change is additive.
`protocol` names the version a side speaks; a missing value is 1.

| Version | Adds |
|---|---|
| 1 | Users since a revision, usage batches, devices, the node directory and load |
| 2 | Node capabilities and draining, profiles, commands and their results |

A node announces 2 in `PollRequest.protocol`; only then does the panel
send it a profile and commands. The panel announces 2 in
`PollResponse.protocol`; only then does the node read a missing profile
as "none assigned" and drop the one it runs. So:

- an old node with a new panel polls as before and never receives a
  profile or a command; the console shows its profile as unsupported and
  refuses commands for it;
- a new node with an old panel keeps the profile it has, if any, and
  holds its command results until a panel acknowledges them.

## Version 2 fields

`NodeInfo`, sent with every poll:

| Field | Meaning |
|---|---|
| `capabilities` | What the node does on command: `profile`, `restart`, `update`, `logs`, `drain` |
| `draining` | The node refuses new sessions. The panel leaves draining nodes out of the directory, so clients stop getting them |

`PollRequest`:

| Field | Meaning |
|---|---|
| `protocol` | 2 |
| `profile` | `{id, revision, error}`: the profile revision the node runs (`""`/0 for its YAML alone), or the one it could not apply with `error` |
| `results` | `[{id, status, output, error}]`: answers to commands, `status` `ok`, `failed` or `unsupported`. Sent until a protocol 2 answer acknowledges the poll that carried them |

`PollResponse`:

| Field | Meaning |
|---|---|
| `protocol` | 2, in every answer |
| `profile` | `{id, revision, settings}` assigned to the node; absent for none |
| `commands` | `[{id, kind, lines}]` queued for the node. Each is sent once |

## Directory entries

Each entry of the node directory (`PollResponse` and the control
stream's `nodes`) is a `config.ClientNode`: `ID`, `Name`, `Group`,
`Groups`, `ServerStaticKeyB64`, `Servers` and, since the panel stores
node countries, `Country` (ISO 3166-1 alpha-2). `Country` is omitted when
empty, so a directory of nodes without one has the bytes and digest it
had before. A node gives `Country` over the control stream only to a
client whose hello names `country` in `fields` (PROTOCOL.md §6.7), so an
older client's digest keeps matching. The panel leaves out of the directory a node that has not
reported, has no static key, drains, or has reached its traffic cap for
the current cap period.

## Profiles

`settings` is `nodeprofile.Settings`:

```json
{
  "transports": [
    {"type": "reality", "listen": ":443", "target_sni": "www.microsoft.com"},
    {"type": "quic", "listen": ":443"},
    {"type": "wss", "listen": ":8443", "path": "/ws"}
  ],
  "deny_domains": ["preset:ru"],
  "deny_cidrs": []
}
```

Transports, when given, replace the YAML's except tunnel listeners; a
WSS listener keeps the YAML WSS listener's certificate, key and ACME
domain. A deny list that is absent keeps the YAML's; an empty one clears
it. The panel validates settings before storing them and the node checks
them again over its YAML. A revision that fails validation or does not
bind is reported with its error and not retried; the node keeps its YAML
until the panel sends another revision. See
[ADR-0007](../../architecture/ADR-0007-node-profiles.md).

## Commands

| Kind | Node action | Result |
|---|---|---|
| `restart` | Records the result, then re-executes itself | `ok` after the restart |
| `update` | Installs the latest release over its binary (checksums verified) and restarts; refused in a container | `ok` with the tag installed, or "already on the latest release" |
| `logs` | Returns the newest `lines` (200 by default, at most 2000) of its log, at most 64 KiB, with join tokens, credentials, client addresses and destinations redacted | `ok` with `output` |
| `drain` / `undrain` | Stops or resumes accepting new connections; sessions in progress carry on. Kept across restarts | `ok` |

The panel keeps a command `queued` until a poll answer carries it, then
`delivered` until the result comes back. A command queued for 10
minutes, or delivered without a result for 15, expires; a result that
arrives later still counts. A node has at most one command of each kind
queued or delivered. A poll answer that is lost after the panel marked
its commands delivered loses them; they expire.
