package notify

import (
	"encoding/json"
	"fmt"
	"strings"
	"text/template"
	"time"
)

// The languages Telegram messages are written in.
const (
	English = "en"
	Russian = "ru"
)

// ValidLanguage reports whether lang is a language messages are written in.
func ValidLanguage(lang string) bool { return lang == English || lang == Russian }

// messagesEN are the Telegram texts per event type, in English. They are
// text/template sources over the event's data; every language has the same
// types (messages_ru.go).
var messagesEN = map[string]string{
	UserCreated:           `User {{.name}} was created.`,
	UserDeleted:           `User {{.name}} was deleted.`,
	UserExpired:           `User {{.name}} has expired.`,
	UserExpiring:          `User {{.name}} expires in {{days .days_left}}, on {{date .expires_at}}.`,
	UserQuotaReached:      `User {{.name}} has used their whole traffic limit of {{bytes .quota}}.`,
	UserQuotaWarning:      `User {{.name}} has used {{.percent}}% of their traffic limit: {{bytes .used}} of {{bytes .quota}}.`,
	UserHoldEnded:         `User {{.name}} connected for the first time; their access runs until {{date .expires_at}}.`,
	NodeJoined:            `Node {{.name}} joined the panel.`,
	NodeOffline:           `Node {{.name}} is offline: no contact since {{when .last_poll_at}}.`,
	NodeOnline:            `Node {{.name}} is back online.`,
	NodeOutdated:          `Node {{.name}} runs {{.version}}, older than the panel's {{.panel_version}}.`,
	NodeActionFailed:      `Node {{.name}} could not {{.kind}}: {{.error}}`,
	NodeTrafficAlert:      `Node {{.name}} has used {{.percent}}% of its traffic cap: {{bytes .used_bytes}} of {{bytes .cap_bytes}}.`,
	NodeTrafficCapReached: `Node {{.name}} reached its traffic cap of {{bytes .cap_bytes}}; clients are not offered it until the period resets.`,
	NodeRenewalDue:        `Node {{.name}} renews in {{days .days_left}}, on {{.renews_on}}.`,
	LoginFailed:           `{{.failures}} failed sign-ins from {{.ip}} within {{.window_minutes}} minutes, the last as "{{.username}}".`,
	BackupFailed:          `The panel backup into {{.dir}} failed: {{.error}}`,
	Test:                  `{{.message}}`,
}

// messagePrefix starts every message, so a shared chat shows where it came
// from.
const messagePrefix = "Veil: "

// templates are the parsed messages per language, then per event type.
var templates = map[string]map[string]*template.Template{
	English: parse(messagesEN, template.FuncMap{"bytes": formatBytes, "date": formatDate, "when": formatWhen, "days": formatDays}),
	Russian: parse(messagesRU, funcsRU),
}

func parse(messages map[string]string, funcs template.FuncMap) map[string]*template.Template {
	out := make(map[string]*template.Template, len(messages))
	for typ, src := range messages {
		out[typ] = template.Must(template.New(typ).Funcs(funcs).Option("missingkey=zero").Parse(src))
	}
	return out
}

// Message renders the plain-text message for an event body in lang; an
// unknown language is English.
func Message(payload []byte, lang string) (string, error) {
	var e struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(payload, &e); err != nil {
		return "", fmt.Errorf("notify: decode event: %w", err)
	}
	byType, ok := templates[lang]
	if !ok {
		byType = templates[English]
	}
	t, ok := byType[e.Type]
	if !ok {
		return messagePrefix + e.Type, nil
	}
	var b strings.Builder
	b.WriteString(messagePrefix)
	if err := t.Execute(&b, e.Data); err != nil {
		return "", fmt.Errorf("notify: render %s: %w", e.Type, err)
	}
	return b.String(), nil
}

// formatBytes writes a JSON number of bytes in binary units.
func formatBytes(v any) string {
	n, _ := v.(float64)
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%.0f B", n)
	}
	exp, div := 0, float64(unit)
	for n/div >= unit && exp < 4 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", n/div, "KMGTP"[exp])
}

func parseTime(v any) (time.Time, bool) {
	s, _ := v.(string)
	t, err := time.Parse(time.RFC3339, s)
	return t.UTC(), err == nil
}

func formatDate(v any) string {
	if t, ok := parseTime(v); ok {
		return t.Format("2 Jan 2006")
	}
	return "an unknown date"
}

func formatWhen(v any) string {
	if t, ok := parseTime(v); ok {
		return t.Format("2 Jan 2006 15:04 UTC")
	}
	return "it joined"
}

func formatDays(v any) string {
	n, _ := v.(float64)
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%.0f days", n)
}
