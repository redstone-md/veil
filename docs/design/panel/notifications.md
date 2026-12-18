# Panel notifications

The panel sends events to webhooks (HMAC-signed JSON) and Telegram
chats. Both are configured in the console under Settings →
Notifications; nothing lives in YAML. Code: `core/internal/panel/notify`
(events, delivery, conditions), `store/notify_*.go` (tables),
`notifications_api.go` (API).

## Events

| Type | When | `data` |
|---|---|---|
| `user.created` | An admin adds a user (one by one, not by import) | user |
| `user.deleted` | An admin deletes a user | user (`id`, `name` only) |
| `user.expiring` | An active user's expiry is within *expiry warning days*; once per user and expiry date | user + `days_left` |
| `user.expired` | Maintenance marks a user expired | user |
| `user.quota_warning` | An active user has used *quota warning %* of their quota; once per usage period | user + `percent` |
| `user.quota_reached` | A poll or maintenance marks a user over quota | user |
| `user.hold_ended` | An on-hold user's first connection starts their expiry | user |
| `node.joined` | A node redeems its join command | node (`id`, `name`) |
| `node.offline` | A node that polled before has not polled for *node offline minutes* | node |
| `node.online` | A node announced offline polls again | node |
| `node.outdated` | A node reports a release older than the panel's (plain `vX.Y.Z` only); once per node and version | node + `panel_version` |
| `node.action_failed` | A node reports that a restart, update, logs, drain or undrain command failed or that it cannot run it | node + `command_id`, `kind`, `status`, `error` |
| `node.traffic_alert` | A node's raw traffic in its cap period reaches its alert share of the cap (and not the cap); once per node and cap period | node + traffic |
| `node.traffic_cap_reached` | A node's raw traffic in its cap period reaches its cap; clients stop getting it until the period resets; once per node and cap period | node + traffic |
| `node.renewal_due` | A node with a renewal day renews within 7 days; once per node and renewal date | node + `renews_on` (YYYY-MM-DD), `days_left`, `provider`, `monthly_cost`, `currency` |
| `admin.login_failed` | 5 failed sign-ins from one address within 15 minutes; at most once per address and hour | `ip`, `failures`, `window_minutes`, `username` |
| `backup.failed` | A scheduled snapshot of the panel database failed, or the check before one could not read the backup settings or the backup directory; once per failure, and after a failure the scheduler waits an hour before it checks again | `dir`, `error` |
| `test` | "Send test" in the console; always delivered | `message` |

User data: `id`, `name`, `status`, `expires_at`, `quota` and `used`
(bytes in the current period), each present when known. Node data: `id`,
`name`, `version`, `last_poll_at`. Traffic data: `cap_bytes`,
`used_bytes`, `percent`, `period_start`. Times are RFC 3339 in UTC. Node
and backup events concern the panel, so only channels without a workspace
receive them.

The first seven `user.*` and `node.joined` come from the audit log: the
dispatcher reads entries past a watermark (`meta.notify_audit_id`) and
stores the events and the new watermark in one transaction, so each entry
is announced once. On PostgreSQL an entry is numbered at insert but seen
at commit, so the reader first takes an advisory lock that every audit
write holds shared, and waits out the writes in flight; an entry
committed late cannot fall below the watermark unread. Migration v10 starts the watermark at the newest
entry, so an upgrade announces nothing from before it. The other events
are conditions the panel checks every 30 seconds; `notify_marks`
remembers which ones were announced.

The thresholds are in Settings → Notifications and
`GET`/`PUT /api/notifications/settings`: `expiry_warning_days` (1–60,
default 3), `quota_warning_percent` (50–99, default 80),
`node_offline_minutes` (1–1440, default 5).

## Payload

Every delivery is the same JSON body:

```json
{
  "version": 1,
  "id": "5f0c8d7e-1b2a-4c3d-9e8f-0a1b2c3d4e5f",
  "type": "user.expiring",
  "created_at": "2026-12-16T12:00:00Z",
  "data": {"id": "…", "name": "alice", "status": "active",
           "expires_at": "2026-12-18T09:30:00Z", "used": 1073741824, "days_left": 2}
}
```

`version` changes only when a field is removed or changes meaning; new
fields and event types may appear at any time. `id` is the same on every
retry, so a receiver can drop duplicates: delivery is at least once.

## Webhooks

A webhook is a URL, an event filter (every event, or the chosen types),
an enabled switch and a signing secret. The secret (`whsec_…`) is shown
once when the webhook is created and when it is rotated; it is stored
sealed with the panel secret, like user keys.

Each delivery is a `POST` with `Content-Type: application/json` and:

| Header | Value |
|---|---|
| `Veil-Event` | The event type |
| `Veil-Delivery` | The event ID |
| `Veil-Timestamp` | Unix seconds when this attempt was sent |
| `Veil-Signature` | `v1=` and the hex HMAC-SHA256 of `<timestamp>.<body>`, keyed with the secret as shown |

A 2xx answer is a success; anything else, a timeout (10 s) or a refused
connection is a failure. Answer bodies are discarded and redirects are
not followed.

### Verifying a delivery

Compute the HMAC over the raw body, compare in constant time, and reject
timestamps far from now to stop replays.

Go:

```go
func verify(secret string, r *http.Request, body []byte) bool {
	ts := r.Header.Get("Veil-Timestamp")
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || math.Abs(float64(time.Now().Unix()-sec)) > 300 {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "." + string(body)))
	want := "v1=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(r.Header.Get("Veil-Signature")), []byte(want))
}
```

Node.js:

```js
import { createHmac, timingSafeEqual } from 'node:crypto';

function verify(secret, headers, rawBody) {
  const ts = headers['veil-timestamp'];
  if (Math.abs(Date.now() / 1000 - Number(ts)) > 300) return false;
  const want = 'v1=' + createHmac('sha256', secret).update(`${ts}.${rawBody}`).digest('hex');
  const got = String(headers['veil-signature'] ?? '');
  return got.length === want.length && timingSafeEqual(Buffer.from(got), Buffer.from(want));
}
```

### Private networks

A webhook URL must be `https`. The panel resolves the host when it dials
and refuses loopback, private (RFC 1918, `fc00::/7`), link-local,
carrier-grade NAT, multicast, reserved and NAT64 addresses, so a webhook
cannot reach the panel's own network. The check runs on the address
actually dialed, which also covers names that resolve, or are changed to
resolve, to such addresses. Deliveries ignore `HTTPS_PROXY`, since a
proxy would resolve the name instead.

An owner can set *Allow private network* on a webhook; it then may use
`http` and any address. Only an owner can turn it on or change the URL of
a webhook that has it.

## Telegram

A Telegram channel is a bot token (from @BotFather), one to ten chats
(a numeric chat ID, negative for groups, or a public channel's
`@username`) and an event filter. The bot must be a member of each chat.
The token is stored sealed and never shown again; it can be replaced.
Each event is sent to each chat as a plain-text message with
`sendMessage` on `https://api.telegram.org`, as its own delivery with its
own retries. Each Telegram channel has a message language, `en` (the
default) or `ru`, chosen in its dialog; the console offers its own
language for a new channel. The texts are templates per language in
`notify/messages.go` and `notify/messages_ru.go`, which must cover the
same event types. Webhook payloads carry no text and stay the same
whatever the language. Telegram's error description is kept in the
delivery log; the token never is.

## Delivery

Events go into an outbox (`notify_events`) with one row per destination
in `notify_deliveries`, a webhook or one Telegram chat, written in the
transaction that stores the event. A dispatcher goroutine, which runs on
the leading panel only (`runLeader`, see ADR-0008), picks up due
deliveries every 5 seconds, and at once after an API change is audited,
sending up to four at a time. A failed delivery is retried 1 minute,
5 minutes, 30 minutes, 2 hours and 12 hours later, then given up: six
attempts. A shutdown or a change of leader stops the dispatcher from
starting deliveries, and an attempt it cuts off before an answer is not
counted: the delivery stays due for the next leader. Order is not
guaranteed.

A channel created with a `workspace` (always the case when a workspace
admin creates it) receives only events about that workspace's users;
a channel without one receives every event of the panel. Events carry
the workspace they concern.

Disabling a channel, or removing an event type or chat from it, drops
its pending deliveries that no longer apply. Every attempt goes into the
channel's delivery log (`notify_attempts`: time, event, chat, status,
error, duration), which keeps the latest 100 per channel. Maintenance
drops events older than 30 days with nothing left to deliver.

## API

All routes need `notifications:manage` (owners and admins) and a console
session; API tokens cannot hold it, since channels carry secrets and can
send panel data anywhere.

| Route | |
|---|---|
| `GET /api/notifications/channels` | Channels with their last attempt |
| `POST /api/notifications/channels` | `{kind: "webhook", name, url, events?, enabled?, allow_private?, workspace?}` answers the channel with `secret`; `{kind: "telegram", name, chat_ids, bot_token, language?, events?, workspace?}` |
| `PATCH /api/notifications/channels/{id}` | Any of `name`, `url`, `chat_ids`, `events`, `enabled`, `allow_private`, `bot_token`, `language` |
| `DELETE /api/notifications/channels/{id}` | |
| `POST /api/notifications/channels/{id}/secret` | A new webhook secret, answered once |
| `POST /api/notifications/channels/{id}/test` | Sends `test` now, answers `{attempts: [...]}` |
| `GET /api/notifications/channels/{id}/attempts` | The latest 50 attempts |
| `GET /api/notifications/events` | `[{type, domain}]` |
| `GET`/`PUT /api/notifications/settings` | The thresholds above |

Validation errors answer 400 with `bad_channel_name`, `bad_webhook_url`,
`webhook_url_not_https`, `webhook_url_private`, `bad_chat_ids`,
`bad_bot_token`, `bad_language`, `bad_events`, `bad_channel_kind`,
`channel_has_no_secret` or `bad_notification_setting`; a non-owner
touching *Allow private network* gets 403 `owner_only`. Changes are
audited as `channel.create`, `channel.update`, `channel.delete`,
`channel.rotate_secret`, `channel.test` and
`notifications.settings_update`.
