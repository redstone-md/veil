package panel

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

// A webhook created in the console receives user.created once the user is
// added, signed so that a receiver holding the secret shown at creation
// can verify it with nothing but HMAC-SHA256.
func TestWebhookDeliveryIsSigned(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	type delivery struct {
		header http.Header
		body   []byte
	}
	got := make(chan delivery, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got <- delivery{r.Header.Clone(), body}
	}))
	defer srv.Close()

	var hook channelView
	mustDecode(t, f.call("POST", "/api/notifications/channels", map[string]any{
		"kind": "webhook", "name": "crm", "url": srv.URL, "allow_private": true, "events": []string{"user.created"},
	}), http.StatusCreated, &hook)
	if hook.Secret == "" {
		t.Fatal("creating a webhook answered no secret")
	}
	mustDecode(t, f.call("POST", "/api/users", map[string]any{"name": "alice"}), http.StatusCreated, nil)
	ctx := context.Background()
	if err := f.p.notifications().ScanAudit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.p.notifications().Dispatch(ctx); err != nil {
		t.Fatal(err)
	}

	d := <-got
	mac := hmac.New(sha256.New, []byte(hook.Secret))
	mac.Write([]byte(d.header.Get("Veil-Timestamp") + "." + string(d.body)))
	want := "v1=" + hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(d.header.Get("Veil-Signature")), []byte(want)) {
		t.Errorf("Veil-Signature = %q, want %q", d.header.Get("Veil-Signature"), want)
	}
	var e struct {
		Version int    `json:"version"`
		ID      string `json:"id"`
		Type    string `json:"type"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.Unmarshal(d.body, &e); err != nil {
		t.Fatal(err)
	}
	if e.Version != 1 || e.Type != "user.created" || e.Data.Name != "alice" ||
		d.header.Get("Veil-Event") != e.Type || d.header.Get("Veil-Delivery") != e.ID {
		t.Errorf("delivery %s with headers %v", d.body, d.header)
	}
	select {
	case extra := <-got:
		t.Errorf("unexpected second delivery %s", extra.body)
	default:
	}
}

// Notifications need notifications:manage, which tokens cannot hold; only
// an owner lets a webhook reach private networks, and other webhooks must
// use https.
func TestNotificationAccess(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	admin := withCookie(f.signIn(t, "ada", authz.RoleAdmin))
	operator := withCookie(f.signIn(t, "otto", authz.RoleOperator))

	if rec := f.send("GET", "/api/notifications/channels", nil, operator); rec.Code != http.StatusForbidden {
		t.Errorf("operator listing channels: %d, want 403", rec.Code)
	}
	private := map[string]any{"kind": "webhook", "name": "lan", "url": "http://10.0.0.5/hook", "allow_private": true}
	if rec := f.send("POST", "/api/notifications/channels", private, admin); rec.Code != http.StatusForbidden {
		t.Errorf("admin allowing private networks: %d, want 403", rec.Code)
	}
	plain := map[string]any{"kind": "webhook", "name": "plain", "url": "http://hooks.example/x"}
	if rec := f.send("POST", "/api/notifications/channels", plain, admin); rec.Code != http.StatusBadRequest {
		t.Errorf("admin adding an http webhook: %d, want 400", rec.Code)
	}
	tg := map[string]any{"kind": "telegram", "name": "ops", "chat_ids": []string{"-100123"},
		"bot_token": "123456:ABCdefGhIJKlmnOPQrstUVwxyz0123456789", "language": "ru"}
	var c channelView
	mustDecode(t, f.send("POST", "/api/notifications/channels", tg, admin), http.StatusCreated, &c)
	if c.Secret != "" || c.Language != "ru" {
		t.Errorf("Telegram channel = %+v, want Russian and no bot token", c)
	}
	german := map[string]any{"language": "de"}
	if rec := f.send("PATCH", "/api/notifications/channels/"+c.ID, german, admin); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "bad_language") {
		t.Errorf("a German Telegram channel: %d %s, want 400 bad_language", rec.Code, rec.Body)
	}

	var tok struct {
		Secret string `json:"secret"`
	}
	mustDecode(t, f.call("POST", "/api/tokens", map[string]any{"name": "ci", "role": "owner"}), http.StatusCreated, &tok)
	if rec := f.send("GET", "/api/notifications/channels", nil, withToken(tok.Secret)); rec.Code != http.StatusForbidden {
		t.Errorf("API token listing channels: %d, want 403", rec.Code)
	}
}

// Chat services put a webhook's token in its path or query, and audit:read
// can be given to API tokens, so the log names only where a webhook points.
func TestWebhookURLChangeIsAuditedWithoutItsSecret(t *testing.T) {
	f := newAPIFixture(t)
	f.login(t)
	const first, second = "https://hooks.example.com/services/T0/B0/first-secret?token=q1", "https://hooks.example.com/services/T0/B0/second-secret"
	var hook channelView
	mustDecode(t, f.call("POST", "/api/notifications/channels", map[string]any{
		"kind": "webhook", "name": "chat", "url": first, "allow_private": true,
	}), http.StatusCreated, &hook)
	mustDecode(t, f.call("PATCH", "/api/notifications/channels/"+hook.ID, map[string]any{"url": second}), http.StatusOK, nil)

	body := f.call("GET", "/api/audit/export", nil).Body.String()
	for _, secret := range []string{"first-secret", "second-secret", "q1"} {
		if strings.Contains(body, secret) {
			t.Errorf("the audit log holds %q:\n%s", secret, body)
		}
	}
	updates := f.audit(t, "action=channel.update").Items
	if len(updates) != 1 || !strings.Contains(string(updates[0].Detail), `"url":{"from":"https://hooks.example.com","to":"https://hooks.example.com"}`) {
		t.Errorf("channel updates = %+v", updates)
	}
}
