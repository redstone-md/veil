package notify

import (
	"fmt"
	"strings"
	"text/template"
)

// messagesRU are the Telegram texts per event type, in Russian.
var messagesRU = map[string]string{
	UserCreated:           `Пользователь {{.name}} создан.`,
	UserDeleted:           `Пользователь {{.name}} удалён.`,
	UserExpired:           `Срок действия пользователя {{.name}} истёк.`,
	UserExpiring:          `Срок действия пользователя {{.name}} истекает через {{days .days_left}}, {{date .expires_at}}.`,
	UserQuotaReached:      `Пользователь {{.name}} израсходовал весь лимит трафика: {{bytes .quota}}.`,
	UserQuotaWarning:      `Пользователь {{.name}} израсходовал {{.percent}}% лимита трафика: {{bytes .used}} из {{bytes .quota}}.`,
	UserHoldEnded:         `Пользователь {{.name}} впервые подключился; доступ действует до {{date .expires_at}}.`,
	NodeJoined:            `Узел {{.name}} подключился к панели.`,
	NodeOffline:           `Узел {{.name}} недоступен: нет связи {{when .last_poll_at}}.`,
	NodeOnline:            `Узел {{.name}} снова в сети.`,
	NodeOutdated:          `На узле {{.name}} версия {{.version}}, она старше версии панели {{.panel_version}}.`,
	NodeActionFailed:      `Узел {{.name}} не выполнил команду «{{action .kind}}»: {{.error}}`,
	NodeTrafficAlert:      `Узел {{.name}} израсходовал {{.percent}}% потолка трафика: {{bytes .used_bytes}} из {{bytes .cap_bytes}}.`,
	NodeTrafficCapReached: `Узел {{.name}} достиг потолка трафика {{bytes .cap_bytes}}; клиентам он не предлагается до начала нового периода.`,
	NodeRenewalDue:        `Узел {{.name}} продлевается через {{days .days_left}}, {{.renews_on}}.`,
	LoginFailed:           `{{attempts .failures}} входа с {{.ip}} за {{.window_minutes}} мин, последняя — под именем «{{.username}}».`,
	BackupFailed:          `Резервное копирование панели в {{.dir}} не удалось: {{.error}}`,
	Test:                  `Проверочное уведомление от панели Veil.`,
}

var funcsRU = template.FuncMap{
	"bytes": formatBytesRU,
	"date":  formatDateRU,
	"when":  formatWhenRU,
	"days":  func(v any) string { return countRU(v, "день", "дня", "дней") },
	"attempts": func(v any) string {
		return countRU(v, "неудачная попытка", "неудачные попытки", "неудачных попыток")
	},
	"action": actionRU,
}

// monthsRU are the months in the genitive case, as a date writes them.
var monthsRU = [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа",
	"сентября", "октября", "ноября", "декабря"}

// pluralRU picks the form of a Russian noun for n: 1 день, 2 дня, 5 дней.
func pluralRU(n int64, one, few, many string) string {
	if n < 0 {
		n = -n
	}
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return few
	}
	return many
}

// countRU writes a JSON number with the noun form it takes.
func countRU(v any, one, few, many string) string {
	f, _ := v.(float64)
	n := int64(f)
	return fmt.Sprintf("%d %s", n, pluralRU(n, one, few, many))
}

// formatBytesRU is formatBytes with Russian units and a decimal comma.
func formatBytesRU(v any) string {
	s := formatBytes(v)
	return strings.NewReplacer(".", ",", "KiB", "КиБ", "MiB", "МиБ", "GiB", "ГиБ", "TiB", "ТиБ", "PiB", "ПиБ",
		" B", " Б").Replace(s)
}

func formatDateRU(v any) string {
	if t, ok := parseTime(v); ok {
		return fmt.Sprintf("%d %s %d", t.Day(), monthsRU[t.Month()-1], t.Year())
	}
	return "в неизвестную дату"
}

// formatWhenRU completes "нет связи …": since a time, or since it joined.
func formatWhenRU(v any) string {
	if t, ok := parseTime(v); ok {
		return fmt.Sprintf("с %s, %s UTC", formatDateRU(v), t.Format("15:04"))
	}
	return "с момента подключения"
}

// actionRU names a node command the way a failure message speaks of it.
func actionRU(v any) string {
	kind, _ := v.(string)
	names := map[string]string{"restart": "перезапуск", "update": "обновление", "drain": "вывод из ротации",
		"undrain": "возврат в ротацию", "logs": "журналы"}
	if name, ok := names[kind]; ok {
		return name
	}
	return kind
}
