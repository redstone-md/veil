package store

// migrationsV16toV17 add the language of Telegram messages and the role
// an API token stands for.
var migrationsV16toV17 = []string{
	// v16 — the language a Telegram channel's messages are written in,
	// 'en' or 'ru'. Webhook payloads carry no text, so webhooks keep 'en'.
	`ALTER TABLE notify_channels ADD COLUMN language TEXT NOT NULL DEFAULT 'en';`,
	// v17 — the role an API token stands for: '' for a token with its own
	// list of scopes, else the role whose permissions it holds as they are
	// at each request.
	`ALTER TABLE api_tokens ADD COLUMN role TEXT NOT NULL DEFAULT '';`,
}
