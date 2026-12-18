# Veil Wire Protocol — VWP/1

**Specification version:** 0.1.0 (Draft)
**Status:** Alpha. Subject to breaking change without notice
until a `1.0` revision is released.

This document specifies the wire format and operational semantics
of the Veil Wire Protocol, version 1 (VWP/1). It is the source of
truth for protocol implementers.

This is intentionally written in an RFC-influenced style so that
the protocol can be implemented from this document alone, without
reference to the Veil source code.

---

## 1. Conventions

The keywords MUST, MUST NOT, REQUIRED, SHALL, SHALL NOT, SHOULD,
SHOULD NOT, RECOMMENDED, MAY, and OPTIONAL in this document are
to be interpreted as described in
[BCP 14](https://www.rfc-editor.org/info/bcp14)
([RFC 2119](https://www.rfc-editor.org/info/rfc2119),
[RFC 8174](https://www.rfc-editor.org/info/rfc8174))
when, and only when, they appear in all capitals.

Numeric values are network byte order (big-endian) unless stated
otherwise.

Field-size notation in tables is given in **octets** (8-bit bytes).

---

## 2. Layered model

VWP/1 is organised in five conceptual layers:

```
+------------------------------------------------+
| 5. Application data (consumer of the tunnel)   |
+------------------------------------------------+
| 4. Session layer    (multiplex, flow control)  |
+------------------------------------------------+
| 3. Cryptographic layer (Noise XK + AEAD)       |
+------------------------------------------------+
| 2. Mimicry layer    (timing, padding, decoy)   |
+------------------------------------------------+
| 1. Transport adapter (QUIC | TLS-Reality |     |
|                       WSS | HTTP/3 MASQUE)     |
+------------------------------------------------+
```

A complete VWP/1 implementation MUST implement all layers.
Implementations MAY support a subset of the transport adapters
in layer 1, but MUST support **at least the QUIC adapter** to be
considered conformant for the v1 baseline.

---

## 3. Cryptographic layer

### 3.1 Handshake

VWP/1 uses the **Noise XK** handshake pattern from the
[Noise Protocol Framework](http://www.noiseprotocol.org/noise.html),
with the following selection:

```
Noise_XK_25519_ChaChaPoly_BLAKE2s
```

That is:
- DH function: X25519
- Cipher: ChaCha20-Poly1305 (RFC 8439)
- Hash: BLAKE2s

The server's static public key is known to the client out of band
(distributed in the user configuration). The client's static key
is transmitted to the server during the handshake (third Noise
message). Per Noise XK, the responder is authenticated at message 1
and the initiator is authenticated by message 3.

The handshake itself always uses the suite above. The **transport
phase** (everything after message 3) may switch to AES-256-GCM when
both peers advertise hardware AES — see §3.7.

On the wire each handshake message is carried as a 2-octet
big-endian length followed by the Noise message. Implementations
SHOULD emit length and body in a single transport write (one TLS
record / QUIC frame rather than a tell-tale 2-byte record).

### 3.2 Prologue

Both parties MUST seed the Noise handshake with a `prologue` value:

```
prologue = "VWP/1" || protocol_id_octet
```

where `protocol_id_octet` is `0x01` for v1 of this protocol.

This binds the handshake to the protocol version and prevents
cross-version confusion attacks.

### 3.3 Session keys

The handshake produces two `CipherState` objects per Noise convention:
one for client → server, one for server → client. Each direction
maintains its own AEAD nonce counter, starting at `0` and incremented
by `1` for each message sent in that direction.

### 3.4 Key rotation

A session MUST rotate keys after the **earlier** of:
- 1 GiB of plaintext encrypted in either direction; or
- 60 minutes of wall-clock session time.

Rotation is performed by issuing a `CONTROL/REKEY` frame
(see §5.3). Both parties derive new ephemeral DH keys, perform
a sub-handshake, and switch to the new `CipherState` instances.

Implementations MUST NOT exceed 2^60 messages in either direction
without rotation, regardless of the time/bytes thresholds.

### 3.5 Anti-replay

Each AEAD message includes its 64-bit counter as the nonce.
The receiver maintains a sliding window of size **1024** messages.

A message is REJECTED if:
- Its counter is more than 1024 below the highest counter seen, OR
- Its counter has already been received within the current window.

A rejected message MUST NOT be processed and MUST be logged at
WARN level. Repeated rejections from the same peer SHOULD trigger
a connection reset.

### 3.6 Forward secrecy

Each rotation generates a fresh ephemeral DH pair. After rotation,
the previous session keys MUST be securely zeroed from memory.

### 3.7 Handshake payloads and transport-cipher negotiation

Noise XK messages 2 and 3 carry encrypted, transcript-authenticated
payloads. VWP/1 uses them for a minimal capability exchange that
needs no extra round trip:

```
caps payload := version:u8 (= 0x01) || flags:u8 || ignored...

flags bit 0 (CAP_AESGCM)
  msg 2, responder → initiator:  "I have hardware AES-GCM"
  msg 3, initiator → responder:  "switch the transport phase to
                                  AES-256-GCM"

flags bit 1 (CAP_DENY_POLICY), msg 2 only
  a deny-policy section follows the flags, before the padding:

  deny-policy section := length:u16 (big-endian) || body[length]
  body := join(domain entries, "\n") || "\n\n" ||
          join(network entries, "\n")              (UTF-8)

flags bit 2 (CAP_DEVICE), msg 3 only
  a device section follows the flags, before the padding:

  device section := id[16] || name_length:u8 || name[name_length]
  name is UTF-8, at most 64 octets
```

**Device.** An initiator that identifies its device sets CAP_DEVICE in
message 3 so the server can count and name the devices behind one user
key. The ID is the first 16 octets of
`SHA-256("veil-device-v1" || platform ID || user public key)`, so it
differs per user. The initiator cuts the name to 64 octets on a
character boundary. A responder keeps at most 64 octets of the
declared name (a longer declared length is capped, not treated as an
overrun) and drops invalid UTF-8 and control characters from it. It
treats a section that overruns the payload as absent and never aborts
the handshake over it.

**Deny policy.** A responder that refuses some targets (`deny_domains`,
`deny_cidrs`) lists them in message 2 so the initiator dials them itself
instead of sending them into a refusal. The body holds the entries as
the responder's configuration has them, presets by name
(`preset:ru`), domain suffixes first, then a blank line, then networks;
either list may be empty. A responder with no deny entries leaves the
bit clear and sends no section. The initiator honours only entries that
name a preset it ships itself (`preset:ru`): it adds those presets to
its own direct rules for the whole session, and its user cannot turn
them off. It MUST ignore every other entry, whether a domain suffix, a
network or an unknown preset, because honouring them would let a
server take arbitrary traffic (up to `0.0.0.0/0`) out of the tunnel.
A section that overruns the payload or lacks the blank line counts as
no policy. Ignored targets take the tunnel, where the responder refuses
them. A bridge in relay mode advertises its own policy; in
tunnel mode it forwards the exit's message 2 unchanged. The section
plus the widest message 2 padding must fit the 4096-octet handshake
message, so a body is at most 2944 octets and a server refuses to
start with a longer one.

Rules:

- A receiver MUST ignore an empty payload, an unknown version,
  unknown flag bits and trailing octets. Releases that predate this
  section send empty payloads and ignore received ones, so every
  combination of old and new peers interoperates and falls back to
  ChaCha20-Poly1305.
- The initiator MAY set CAP_AESGCM in message 3 only if the responder
  set it in message 2 **and** the initiator itself has hardware AES.
  A responder that receives CAP_AESGCM it did not offer MUST abort
  the handshake.
- Because both payloads are encrypted under the handshake keys and
  bound into the transcript hash, an on-path attacker can neither
  read nor strip them (no downgrade).

When AES-256-GCM is selected, each direction's transport key is
derived from the 32-octet ChaCha transport key `k` that the Noise
`Split()` produced for that direction:

```
k_aes = HKDF-SHA256(ikm = k, salt = empty,
                    info = "VWP/1 transport aes-256-gcm", L = 32)
nonce = 0x00000000 || uint64_be(counter)   // Noise AESGCM layout
```

**Padding.** All three handshake payloads also carry random padding
(message 1: 180–560 octets, message 2: 60–1100, message 3: 40–380).
Without it the messages have fixed lengths and are the first
application records after the outer TLS handshake, which makes them an
easy signature. Message 1's payload is padding only. Messages 2 and 3
always start with the caps header when padded, so padding can never
be parsed as flags, and the deny-policy section (message 2) and the device
section (message 3) are read only when their flag is set, so padding
can never be parsed as either. Earlier releases ignore all handshake payloads,
and the 4096-octet handshake-message limit is unchanged.

With ChaCha20-Poly1305 the nonce is `0x00000000 || uint64_le(counter)`
exactly as in the Noise specification. Counters start at 0 in both
cases and the record format (§4) is unchanged.

Rationale: on CPUs with AES-NI / ARMv8 crypto extensions AES-GCM is
3-5x cheaper per byte than ChaCha20-Poly1305, which roughly halves
the server's CPU per gigabit. Devices without hardware AES (older
ARMv7 phones) keep ChaCha, which is faster there.

---

## 4. Frame format

All session-layer payloads are exchanged as **frames**.

```
 0                   1                   2                   3
 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0 1
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|     Type      |     Flags     |          Reserved             |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                          Stream ID                            |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|        Payload Length         |         Padding Length        |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                                                               |
~                          Payload                              ~
|                                                               |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
|                                                               |
~                          Padding                              ~
|                                                               |
+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+-+
```

Field definitions:

| Field          | Size (octets) | Description                                           |
|----------------|---------------|-------------------------------------------------------|
| Type           | 1             | Frame type, see §5                                    |
| Flags          | 1             | Frame flags, see §4.1                                 |
| Reserved       | 2             | MUST be zero on send, MUST be ignored on receive      |
| Stream ID      | 4             | Stream identifier (see §6). Frames not associated with a stream use Stream ID `0` |
| Payload Length | 2             | Length of the Payload field in octets, 0 to 16383     |
| Padding Length | 2             | Length of the Padding field in octets, 0 to 16383     |
| Payload        | variable      | Frame-type-specific data                              |
| Padding        | variable      | Random or PRNG-derived bytes; MUST be ignored on receive |

A complete frame MUST NOT exceed 32 KiB after AEAD overhead.

### 4.1 Flags

| Bit | Name           | Meaning                                                       |
|-----|----------------|---------------------------------------------------------------|
| 0   | END_STREAM     | This frame closes its stream (only valid for STREAM_DATA)     |
| 1   | COMPRESSED     | Payload is zstd-compressed (per-stream opt-in)                |
| 2   | STOP_SENDING   | The sender reads the stream no more (only valid for STREAM_CLOSE, see §6.2) |
| 3–7 | Reserved       | MUST be zero on send, MUST be ignored on receive              |

---

## 5. Frame types

| Code   | Name              | Stream-scoped? | Description                              |
|--------|-------------------|:--------------:|------------------------------------------|
| `0x01` | STREAM_DATA       | yes            | Application payload for a stream         |
| `0x02` | STREAM_OPEN       | yes            | Open a new stream                        |
| `0x03` | STREAM_CLOSE      | yes            | Close a stream                           |
| `0x04` | PING              | no             | Liveness probe                           |
| `0x05` | PONG              | no             | Response to PING                         |
| `0x06` | WINDOW_UPDATE     | yes            | Adjust per-stream flow-control window    |
| `0x07` | CONTROL           | no             | Control-plane operations (see §5.3)      |
| `0xFF` | PADDING_ONLY      | no             | Carries no payload; mimicry filler       |

Frame codes not listed MUST cause the receiver to terminate the
connection with `ERR_PROTOCOL_VIOLATION`.

### 5.1 STREAM_OPEN

Payload format:

| Field           | Size | Description                          |
|-----------------|------|--------------------------------------|
| Stream Type     | 1    | `0x01` = TCP-like reliable, `0x02` = datagram (future), `0x03` = tunnel (§6.6), `0x04` = control (§6.7) |
| Initial Window  | 4    | Initial receive window in bytes      |
| Metadata Len    | 2    | Length of the metadata blob          |
| Metadata        | var  | Stream-type-specific (e.g. SOCKS5-equivalent target address for `0x01`) |

For `Stream Type = 0x01`, the metadata blob is:

| Field        | Size | Description                          |
|--------------|------|--------------------------------------|
| Address Type | 1    | `0x01`=IPv4, `0x02`=IPv6, `0x03`=domain |
| Address      | var  | 4 octets, 16 octets, or 1 octet length + domain  |
| Port         | 2    | Destination port                     |

### 5.2 PING / PONG

Both frames carry an 8-octet opaque token in the payload. The PONG
MUST echo the token from the corresponding PING.

PING SHOULD be sent at intervals jittered around 30 seconds when
the connection is otherwise idle.

Reference implementation: each side sends a PING immediately after
the session starts and then every 20 seconds. Its token is the
sender's monotonic send time in nanoseconds; the token is opaque to
the peer, which only echoes it. The PONG yields a round-trip-time
sample, smoothed with an RFC 6298 EWMA (α = 1/8), that drives
flow-control auto-tuning (§6.3) and is surfaced to clients as
latency. A session that receives no record at all for three
keep-alive intervals is torn down so the client can reconnect.

### 5.3 CONTROL

Payload format:

| Field        | Size | Description |
|--------------|------|-------------|
| Op Code      | 1    | Control op (see below) |
| Op Payload   | var  | Op-specific data |

| Op Code | Name              | Description                                  |
|---------|-------------------|----------------------------------------------|
| `0x01`  | CAPABILITIES      | Negotiate supported features (see §7)        |
| `0x02`  | REKEY             | Trigger a key rotation                       |
| `0x03`  | DISCONNECT        | Graceful close with reason                   |
| `0x04`  | SERVER_CONFIG_HINT| Server-side hints (e.g. recommended SNI list seed) |

### 5.4 PADDING_ONLY

Carries no payload (`Payload Length = 0`). The Padding field MAY be
of any length up to the frame size limit. Receivers MUST silently
ignore the contents.

---

## 6. Session layer

### 6.1 Stream identifiers

Stream IDs are 32-bit unsigned integers. ID `0` is reserved for
session-level frames (PING, CONTROL, etc.).

- IDs initiated by the client are **odd**: 1, 3, 5, …
- IDs initiated by the server are **even, non-zero**: 2, 4, 6, …
- Each side maintains a monotonically increasing counter for its
  next-ID-to-issue.
- IDs MUST NOT be reused within a session.

### 6.2 Stream lifecycle

```
                      STREAM_OPEN
          IDLE  --------------------->  OPEN
                      STREAM_DATA*
                      WINDOW_UPDATE*
                      STREAM_DATA*
          OPEN  -----------+
            |              |
  END_STREAM|              |STREAM_CLOSE
            v              v
   HALF_CLOSED         CLOSED
            |
            |STREAM_CLOSE
            v
        CLOSED
```

Either side MAY send STREAM_CLOSE at any time. It ends the sender's
direction, as END_STREAM does; the reference implementation sends it
for a half-close and keeps reading.

A side that stops reading as well while the peer is still sending
(its application closed the connection mid-transfer) sets
STOP_SENDING on its STREAM_CLOSE, or sends a second STREAM_CLOSE with
it once its own direction is already closed. The receiver then stops
sending on the stream: pending writes fail, and the stream is CLOSED
for both sides. Without it the peer's writer would wait for window
credit that never comes until the session ends. A receiver that
predates the flag ignores it (§4.1) and treats the frame as a plain
STREAM_CLOSE.

### 6.3 Flow control

Each stream has independent receive and send windows.

- **Initial window:** advertised in `STREAM_OPEN` (typically 256 KiB).
- **WINDOW_UPDATE** payload: 4-octet unsigned integer, the number of
  bytes by which the sender's send window MAY be increased.
- A sender MUST NOT transmit more bytes on a stream than its current
  send window permits.
- Implementations SHOULD send WINDOW_UPDATE frames to refill the
  window before it is fully exhausted to avoid stalling.

A session-level window also exists, advertised in CAPABILITIES.

Reference-implementation behaviour (normative where marked):

- **Batched updates.** A receiver emits one WINDOW_UPDATE per
  quarter window consumed rather than per frame. A sender holding
  data MAY wait for at least 2 KiB of credit before sending
  (silly-window avoidance) and otherwise sends as much as its credit
  allows. With windows of at least 4 KiB this cannot deadlock: with
  an empty receive buffer the sender still holds at least three
  quarters of the window as credit.
- **Auto-tuning.** If a receiver consumed half its window in less
  than two smoothed RTTs and its application caught up with the
  queue meanwhile, the window — not the application — is the
  bottleneck: the receiver doubles its window (up to 16 MiB by
  default) and adds the growth to the next WINDOW_UPDATE. If instead
  the queue never fell below half the window, the application is the
  bottleneck: the receiver halves its window (down to 64 KiB) by
  withholding credit for bytes it has already consumed, so the
  sender never holds credit past the smaller window. Slow consumers
  never trigger growth, so they never pin large buffers.
- **Lazy buffers.** The window is a credit limit, not an allocation;
  receive memory is held only for bytes actually queued.
- **Overrun (normative).** A receiver whose peer sends past the
  granted window MUST abort that stream (and MAY send STREAM_CLOSE);
  it MUST NOT block the session's frame dispatcher waiting for room,
  which would stall every other stream.
- **Initial-window clamp.** A receiver MAY clamp the
  `Initial Window` of a peer-opened stream to its own maximum; a
  well-behaved peer never comes close.

### 6.4 Multiplexing

Many streams share a single VWP/1 session. Frame interleaving is
at the implementer's discretion, subject to flow-control constraints.
Implementations SHOULD interleave to avoid head-of-line blocking
across logical flows.

When the underlying transport is QUIC, the session SHOULD map each
VWP/1 stream onto a QUIC stream, deferring multiplexing to QUIC.
When the underlying transport is TCP-derived (TLS-Reality, WSS),
the session MUST implement multiplexing internally.

### 6.5 Early-frame padding

The first six STREAM_DATA frames of every stream, in both directions,
carry random padding (0–1024 octets) and are split at random points.
A tunnelled HTTPS connection starts with an inner TLS handshake of
well-known message sizes. Without padding each inner message would
surface as one outer record of predictable size — the classic
TLS-in-TLS fingerprint. Padding is part of the frame format (§4), so
receivers of any release skip it. Padding does not count against
flow-control credit.

### 6.6 Tunnel streams (bridges)

`StreamType = 0x03` (TUNNEL) carries a complete VWP/1 connection of
another client — its Noise XK handshake and every record after it —
as opaque bytes. A bridge opens a tunnel stream on one of its
long-lived sessions to an exit for every client connection it
forwards blind. The exit runs a Noise XK responder on the stream
exactly as on a fresh transport connection: it authenticates the
inner client against its own authorisation backend and serves the
inner session normally. The bridge never sees the inner keys or
targets.

- The STREAM_OPEN target of a tunnel stream is the placeholder
  `tunnel.veil.invalid:1`. A server predating this section treats it
  as a TCP destination, fails to resolve the reserved `.invalid` TLD
  and closes the stream, so bridges fail fast instead of connecting
  anywhere.
- A server MAY refuse tunnel streams (`accept_tunnels: false`) by
  closing them.
- Flow control, keep-alive and stall detection apply to the inner and
  outer sessions independently.
- On a Reality listener a bridge accepts the auth secret derived from
  each exit's static key (§9.2.1) in addition to its own. The matching
  secret tells it which exit the client pinned. The certificate it
  forges is bound to that secret, so the client's binding check
  passes.

See [BRIDGES.md](BRIDGES.md) for deployment.

### 6.7 Control streams

`StreamType = 0x04` (CONTROL) carries one request and one answer
between a client and the server its session ends at. Each is a single
JSON object followed by `\n`; the server closes the stream after
answering. A request over 4 KiB is answered `{"error":"request too
large"}`. Failures are answered `{"error":"<message>"}`, where the
message is one of `bad request`, `request too large`, `unknown op`,
`unknown device` or `internal error`; the server never sends the cause
of an internal error. Success answers are the values below.

| Request | Answer |
|---------|--------|
| `{"op":"hello","nodes_digest":"<hex>","fields":["country"]}` | `{"state":"full"\|"limited","nodes":[...],"nodes_digest":"<hex>","load":{"<node id>":<n>}}`; `nodes` only when the digest differs |
| `{"op":"devices"}` | `[{"id":"<hex>","name":"...","last_seen":<unix>,"current":<bool>}]` |
| `{"op":"remove_device","id":"<hex>"}` | `{}` |

Any other `op` is answered `{"error":"unknown op"}`.

- The STREAM_OPEN target is the placeholder `control.veil.invalid:1`;
  a server predating control streams fails to resolve it and closes
  the stream.
- On a `limited` session the server closes every stream that is not a
  control stream at once, without dialing or forwarding anything. Its
  first hello answers `limited`; a later one answers `full` once the
  user has a free device slot, freed by any device. The client asks
  every 30 s while limited and on `full` opens a new session, which
  takes the slot.
- A server without a control handler closes control streams.
- `nodes` is the nodes of the user's groups, group by group, and its
  digest is that of the list. A node in several of them is listed
  once, where it first appears, with `Groups` naming each and `Group`
  the first. A node may carry `Country`, its ISO 3166-1 alpha-2 code,
  for the client to show; it is left out when the panel has none.
- `fields` names the optional node fields the client keeps; it is
  optional and its one defined value is `country`. The server leaves
  out of `nodes`, and out of the list its digest covers, every optional
  field the client did not name. A client that predates `Country` sends
  no `fields` and drops the field when it stores its nodes, so its
  digest still matches the server's and it receives `nodes` only when
  the list changes. A server that predates `fields` ignores it.
- `load` covers the user's nodes only, whether
  `nodes` is sent or not. An empty list is left out like an
  unchanged one, so a new digest without `nodes` means no nodes. A
  server that holds no node directory (no panel, or none received yet)
  answers with the requester's own digest, so the client keeps its
  list. So does a server for a session a bridge tunnelled to it
  (§6.6), with no `load`: the client reaches it at the bridge's
  address, which the directory does not list.
- A client takes `nodes` only when they list the server its session
  ends at (by static key). A list without it came through a bridge,
  such as an older relay bridge that forwards control streams to its
  exit, and the client keeps its own.
- `devices` lists the user's devices the panel accepted, then those
  still waiting for it. Removing the device the session belongs to
  ends the session; the answer may not arrive before it closes.

### 6.8 Record coalescing

Several AEAD records MAY be written to the transport in one write;
the receiver parses the byte stream record by record (§4) and cannot
tell the difference. The reference implementation coalesces records
from concurrent streams into a single transport write ("group
commit") and, on the Reality transport, gathers the resulting TLS
records into one socket write. Nothing on the wire changes; the
effect is fewer syscalls and fewer, fuller TLS records under load.

---

## 7. Capability negotiation

The first CONTROL frame in each direction MUST be a CAPABILITIES op.
Each side advertises:

```
CAPABILITIES payload:

  uint8   protocol_version_major
  uint8   protocol_version_minor
  uint16  supported_transports_bitfield
  uint16  supported_ciphers_bitfield
  uint32  session_window_initial
  uint16  feature_flags_bitfield
  uint8   mimicry_profile_count
  [for each profile:]
    uint8  profile_id
```

`supported_transports_bitfield`:
| Bit | Transport         |
|-----|-------------------|
| 0   | QUIC              |
| 1   | TLS-Reality       |
| 2   | WebSocket-over-TLS |
| 3   | HTTP/3 MASQUE     |

`feature_flags_bitfield`:
| Bit | Feature           |
|-----|-------------------|
| 0   | Decoy traffic     |
| 1   | Statistical mimicry |
| 2   | PQC hybrid keyex  |
| 3   | Datagram streams  |

Unknown bits MUST be ignored. Both peers operate using the
intersection of their advertised capabilities.

---

## 8. Mimicry layer

The mimicry layer applies between the cryptographic and transport
layers. It transforms a stream of cipher-text frames into a wire
sequence whose statistical properties match a chosen reference
profile.

A **mimicry profile** is a tuple of distributions:

- **Packet size distribution** `P_size`
- **Inter-arrival time distribution** `P_iat`
- **Burst length distribution** `P_burst`

Profiles are identified by a single octet. The following are reserved:

| Profile ID | Description                          |
|------------|--------------------------------------|
| `0x00`     | None (raw, no mimicry)               |
| `0x01`     | Generic browser browsing             |
| `0x02`     | Video streaming (480p)               |
| `0x03`     | Short-form social media scroll       |
| `0x04`     | Messaging (Telegram-style idle)      |
| `0x05`     | Search-and-browse                    |
| `0x06`–`0x7F` | Reserved for future standard profiles |
| `0x80`–`0xFF` | Implementation-defined / experimental |

The selected profile is exchanged via CAPABILITIES (or via a
SERVER_CONFIG_HINT after capability negotiation).

To meet the chosen profile, the implementation:

1. Samples target packet sizes from `P_size` and pads the next outgoing
   AEAD message to that size using PADDING_ONLY frames or
   per-frame Padding fields.
2. Samples inter-arrival times from `P_iat` and delays sends to match.
3. When a real-traffic burst is shorter than `P_burst` would expect,
   emits PADDING_ONLY frames to extend it.

The mimicry layer adds **latency** and **bandwidth overhead**.
Implementations MUST allow the user to disable mimicry (`profile = 0x00`)
when not needed.

---

## 9. Transport adapters

When a client knows several adapters for one server, it SHOULD try
them in its configured order, in the manner of Happy Eyeballs
([RFC 8305](https://www.rfc-editor.org/rfc/rfc8305) section 5): start
the first at once, start each next one after a connection attempt
delay or as soon as an attempt fails, keep the first connection to
finish its adapter handshake, and abandon the rest. The session stays
on that adapter until it ends. The reference client waits 250 ms, the
RFC's recommendation. A TLS-Reality handshake (TCP, then TLS 1.3) takes
one round trip more than QUIC, so Reality listed first still wins on
paths with a round-trip time below that delay.

### 9.1 QUIC adapter

- Underlying: UDP. ALPN: `h3`.
- TLS layer uses uTLS to mimic a recent Chrome or Firefox fingerprint.
- 0-RTT MUST be disabled by default.
- Each VWP/1 stream maps to one QUIC stream.

### 9.2 TLS-Reality adapter

The "Reality" technique avoids needing a domain owned by the operator.

Operation summary:
1. Client sends a TLS ClientHello with `SNI = <real_target_domain>`
   (chosen from the dynamic SNI pool) and an authentication token
   embedded in a TLS extension.
2. Server receives the ClientHello, extracts and verifies the token.
3. **If the token is valid**: the server completes the TLS handshake
   itself (presenting a certificate it pre-generates whose chain leads
   to the legitimate target), then upgrades the connection to VWP/1.
4. **If the token is invalid or absent**: the server transparently
   proxies the entire TLS session to `<real_target_domain>:443`,
   making active probes see the real target site.

#### 9.2.1 Reference implementation

- **Token.** The 32-octet TLS `legacy_session_id` carries
  `nonce(16) || HMAC-SHA256(secret, nonce || minute_bucket)[:16]`,
  `secret = SHA-256("VEIL-REALITY-V1\0" || server_static_pub)`.
  ±5 one-minute buckets are accepted; nonces are remembered for that
  window, so a replayed ClientHello is spliced like any probe.
- **TLS 1.3 only** on the authenticated path (in TLS 1.2 the forged
  certificate would cross the wire in clear text); ALPN `h2` /
  `http/1.1` like a real web server.
- **Certificate shaping.** The server probes the target once in the
  background and forges a self-signed certificate with the target
  leaf's key type (RSA size / ECDSA curve / Ed25519) and padded — with
  plausible sub-domain SANs — to the size of the target's whole chain,
  so the encrypted Certificate / CertificateVerify records have the
  target's lengths. Until the probe finishes, an RSA-2048,
  two-certificate-sized default is served.
- **Certificate binding.** The forged certificate's serial number is
  `HMAC-SHA256(secret, "VEIL-REALITY-CERT-V1\0" || SPKI)[:16]` with
  the top bits set to look like a CA-issued 127-bit serial. The client
  checks it. A certificate that is not ours means the handshake was
  answered by someone else (e.g. a middlebox relaying it to the real
  site — "active spoofing"): the client then does **not** send any
  Veil bytes; it performs an ordinary `GET /` over h2 or HTTP/1.1 like
  the browser its ClientHello claims to be, reads the response, closes
  and reports the interception. For compatibility, a single
  self-signed certificate with serial 1 (servers predating binding) is
  accepted.

### 9.3 WebSocket-over-TLS adapter

- Underlying: TCP + TLS 1.3.
- The TLS handshake uses uTLS for fingerprint mimicry.
- The HTTP upgrade path uses a randomised but realistic URL
  (e.g. `/api/v1/sync`, `/static/app.js`) configured per-deployment.
- Headers MUST match a real browser's WS upgrade request.
- VWP/1 frames are carried in WebSocket binary frames.
- A single WS connection carries the entire VWP/1 session;
  multiplexing is handled internally per §6.4.

### 9.4 HTTP/3 MASQUE adapter

- Implements [RFC 9298](https://www.rfc-editor.org/rfc/rfc9298)
  CONNECT-UDP for tunnelling.
- The MASQUE proxy endpoint URL is configured per-deployment.
- This is the highest-stealth transport but requires HTTP/3 support
  on the server and a sufficiently modern intermediate stack.

---

## 10. Error codes

Used in `CONTROL/DISCONNECT` and other error contexts.

| Code     | Name                       | Description |
|----------|----------------------------|-------------|
| `0x0000` | NO_ERROR                   | Graceful close |
| `0x0001` | ERR_PROTOCOL_VIOLATION     | Frame format or state-machine violation |
| `0x0002` | ERR_AUTH_FAILED            | Noise handshake failure |
| `0x0003` | ERR_REPLAY_DETECTED        | Replay-window violation |
| `0x0004` | ERR_KEY_ROTATION_REQUIRED  | Threshold reached |
| `0x0005` | ERR_FLOW_CONTROL_VIOLATION | Sender exceeded window |
| `0x0006` | ERR_INTERNAL               | Generic implementation failure |
| `0x0007` | ERR_QUOTA_EXCEEDED         | Per-user quota reached |
| `0x0008` | ERR_REVOKED                | User key has been revoked |
| `0xFFFF` | ERR_UNKNOWN                | Catch-all |

---

## 11. Conformance

A VWP/1 implementation is **conformant** if it:

1. Implements all REQUIRED frame types and the QUIC transport adapter.
2. Correctly performs Noise XK handshake and key rotation per §3.
3. Honours flow control per §6.3.
4. Performs CAPABILITIES negotiation per §7.
5. Passes the published reference test vectors (vectors will be
   published alongside this spec at `docs/test-vectors/`).

Implementations MAY add transport adapters and mimicry profiles
beyond this baseline.

---

## 12. Security considerations

This section is intentionally minimal in this draft. The full
security analysis lives in the [threat model](THREAT_MODEL.md);
implementers MUST read it.

Key items to highlight here:

- Servers MUST validate received Noise messages strictly. Any
  deviation from the expected XK pattern MUST result in connection
  termination, not a partial-state retention.
- Implementations MUST use constant-time comparison for
  authentication tokens and MAC checks.
- Random data used in padding MUST come from a CSPRNG. A weak
  PRNG can leak state to a sophisticated observer.
- Implementations MUST clear sensitive material from memory at
  rotation and session close, where the language permits.

---

## 13. IANA / registry considerations

VWP/1 does not currently register anything with IANA. The protocol
ID octet (§3.2), frame type codes (§5), control op codes (§5.3),
mimicry profile IDs (§8), and error codes (§10) are governed by
this document. New code points are added by a versioned revision
of this specification.

---

## 14. References

- Noise Protocol Framework — http://www.noiseprotocol.org/noise.html
- RFC 8439 — ChaCha20 and Poly1305
- BLAKE2 — https://www.blake2.net/
- RFC 9000 — QUIC
- RFC 9298 — HTTP/3 MASQUE CONNECT-UDP
- BCP 14 — Key words for use in RFCs
- The Veil [threat model](THREAT_MODEL.md)

---

## Appendix A. Panel sync protocol

A panel (the web console that keeps users for many servers) and its
nodes speak a separate HTTP/JSON protocol, not VWP. It is summarised
here so the panel side can be implemented from this document;
[design/panel/sync.md](design/panel/sync.md) gives the operational
detail and the Go types are in `core/internal/panelsync`.

### A.1 Transport and endpoints

The node always connects to the panel over HTTPS; the panel never
connects to a node. A self-signed panel is trusted by the SPKI pin its
join token carries, any other by the system roots.

| Request | Body | Answer |
|---|---|---|
| `POST /sync/v1/join` | `{"secret": "<join token secret>"}` | `{"node_id": "…", "node_secret": "…"}`; 410 for a used or expired token |
| `POST /sync/v1/poll` | `PollRequest` | `PollResponse`; 409 `{"last_seq": n}` when the request's usage batch number is below what the panel accepted |

Polls carry `Authorization: Bearer <node_id>.<node_secret>`. A request
without a valid credential or token is answered with an empty 404, as
an unknown path is. The node polls again after `poll_after_s` seconds
and backs off from 5 to 60 seconds on failures.

### A.2 Versions

Both sides MUST ignore fields they do not know, so every change is
additive and the paths keep `v1`. `protocol` carries the version a side
speaks; an absent value means 1.

- Version 1: users changed since a revision, usage batches, devices,
  the node directory and per-node load.
- Version 2: node capabilities and draining, profiles, commands and
  their results.

The panel MUST send `profile` and `commands` only to a node whose
request carried `protocol` 2 or more, and ignores `profile` and
`results` from any other. The node MUST treat a missing `profile` as
"none assigned", and drop the results it sent, only in an answer whose
`protocol` is 2 or more; from an older panel it keeps its profile and
sends its results again.

### A.3 Version 2 fields

In `PollRequest.info` (sent with every poll):

```json
{
  "capabilities": ["profile", "drain", "logs", "restart", "update"],
  "draining": true
}
```

`capabilities` lists what the node does on command; `restart` is
present only where the process can re-execute itself (Unix), and
`update` only where it can also replace its binary (Unix, outside a
container). `draining` is present while the node refuses new
sessions; the panel then leaves it out of the client directory.

In `PollRequest`:

```json
{
  "protocol": 2,
  "profile": {"id": "…", "revision": 7, "error": "…"},
  "results": [{"id": "…", "status": "ok", "output": "…", "error": "…"}]
}
```

`profile` is the profile revision the node runs (`""` and 0 for its own
configuration alone), or the one it could not apply, with `error`.
`status` is `ok`, `failed` or `unsupported`; a node sends a result in
every poll until an answer with `protocol` 2 acknowledges the poll that
carried it.

In `PollResponse`:

```json
{
  "protocol": 2,
  "profile": {
    "id": "…",
    "revision": 7,
    "settings": {
      "transports": [
        {"type": "reality", "listen": ":443", "target_sni": "www.example.com", "target_addr": "www.example.com:443"},
        {"type": "quic", "listen": ":443"},
        {"type": "wss", "listen": ":8443", "path": "/ws"}
      ],
      "deny_domains": ["preset:ru"],
      "deny_cidrs": []
    }
  },
  "commands": [{"id": "…", "kind": "logs", "lines": 200}]
}
```

`protocol` is 2 in every answer. `profile` is absent when none is
assigned. In `settings`, absent `transports` keep the node's own; an
absent deny list keeps the node's, an empty one clears it. A Reality
`target_addr` defaults to `<target_sni>:443` and MUST resolve to a
public address: the node refuses a profile whose target resolves to a
private, loopback, link-local or carrier-grade NAT address, and checks
each address it splices to again. A revision that fails the node's
checks leaves the node on the profile it had; one whose listeners do
not bind sends it back to its own listeners. Either is reported with
its error and not retried until a new revision arrives.

`kind` is one of `restart`, `update`, `logs` (with `lines`), `drain`
and `undrain`, and each command is sent once. A node answers a kind it
lacks the capability for with `unsupported`.
