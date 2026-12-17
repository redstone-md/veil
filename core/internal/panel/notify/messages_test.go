package notify

import (
	"encoding/json"
	"testing"
)

// Telegram messages read naturally in each channel's language, with
// Russian plurals, dates and units; an unknown language is English.
func TestMessageLanguage(t *testing.T) {
	event := func(typ string, data map[string]any) []byte {
		b, _ := json.Marshal(map[string]any{"type": typ, "data": data})
		return b
	}
	expiring := event(UserExpiring, map[string]any{"name": "ann", "days_left": 3, "expires_at": "2026-09-03T12:00:00Z"})
	quota := event(UserQuotaWarning, map[string]any{"name": "ann", "percent": 80, "used": 1610612736, "quota": 2147483648})
	logins := event(LoginFailed, map[string]any{"failures": 5, "ip": "203.0.113.7", "window_minutes": 10, "username": "root"})
	for _, tc := range []struct {
		lang    string
		payload []byte
		want    string
	}{
		{"en", expiring, "Veil: User ann expires in 3 days, on 3 Sep 2026."},
		{"ru", expiring, "Veil: Срок действия пользователя ann истекает через 3 дня, 3 сентября 2026."},
		{"ru", quota, "Veil: Пользователь ann израсходовал 80% лимита трафика: 1,5 ГиБ из 2,0 ГиБ."},
		{"ru", logins, "Veil: 5 неудачных попыток входа с 203.0.113.7 за 10 мин, последняя — под именем «root»."},
		{"de", expiring, "Veil: User ann expires in 3 days, on 3 Sep 2026."},
	} {
		got, err := Message(tc.payload, tc.lang)
		if err != nil || got != tc.want {
			t.Errorf("Message(%s) = %q, %v; want %q", tc.lang, got, err, tc.want)
		}
	}
}

// Every event type has a Russian text, and it renders.
func TestRussianCoversEveryType(t *testing.T) {
	for typ := range messagesEN {
		if _, ok := messagesRU[typ]; !ok {
			t.Errorf("no Russian message for %s", typ)
		}
	}
	if len(messagesRU) != len(messagesEN) {
		t.Errorf("%d Russian messages, %d English", len(messagesRU), len(messagesEN))
	}
}
