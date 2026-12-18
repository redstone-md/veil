package store

// migrationsV16toV20 add the language of Telegram messages.
var migrationsV16toV20 = []string{
	// v16 — the language a Telegram channel's messages are written in,
	// 'en' or 'ru'. Webhook payloads carry no text, so webhooks keep 'en'.
	`ALTER TABLE notify_channels ADD COLUMN language TEXT NOT NULL DEFAULT 'en';`,
}
