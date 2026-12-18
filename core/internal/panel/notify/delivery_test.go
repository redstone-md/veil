package notify

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// A webhook on a loopback address is refused at dial time, and the
// endpoint never hears from the panel, until the channel may reach private
// networks.
func TestGuardRefusesLoopbackUnlessAllowed(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	c := f.channel(store.Channel{Kind: store.ChannelWebhook, Name: "local", URL: rc.URL})

	got, err := f.svc.Test(f.ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].OK() || !strings.Contains(got[0].Error, ErrPrivateAddress.Error()) {
		t.Errorf("attempt to %s = %+v, want refused as private", rc.URL, got[0])
	}
	if n := len(rc.types(t)); n != 0 {
		t.Fatalf("endpoint got %d requests through the guard", n)
	}

	c.AllowPrivate = true
	if got, err = f.svc.Test(f.ctx, c); err != nil || !got[0].OK() {
		t.Fatalf("allowed attempt = %+v, %v; want delivered", got, err)
	}
	if types := rc.types(t); len(types) != 1 || types[0] != Test {
		t.Errorf("endpoint got %v, want one test event", types)
	}
}

// A failing endpoint is retried after 1m, 5m, 30m, 2h and 12h, and then
// given up: six attempts, none before it is due.
func TestFailedDeliveryRetriesOnSchedule(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	rc.reply(http.StatusServiceUnavailable, "")
	f.channel(store.Channel{Kind: store.ChannelWebhook, Name: "down", URL: rc.URL, AllowPrivate: true})
	f.node("n1")
	f.now = f.now.Add(10 * time.Minute)
	f.check() // node.offline, attempt 1

	for i, wait := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 12 * time.Hour} {
		f.now = f.now.Add(wait - time.Second)
		if err := f.svc.Dispatch(f.ctx); err != nil {
			t.Fatal(err)
		}
		if n := len(rc.types(t)); n != i+1 {
			t.Fatalf("retry %d came early: %d attempts %v before it was due", i+1, n, wait)
		}
		f.now = f.now.Add(time.Second)
		if err := f.svc.Dispatch(f.ctx); err != nil {
			t.Fatal(err)
		}
		if n := len(rc.types(t)); n != i+2 {
			t.Fatalf("after %v: %d attempts, want %d", wait, n, i+2)
		}
	}
	f.now = f.now.Add(48 * time.Hour)
	if err := f.svc.Dispatch(f.ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(rc.types(t)); n != 6 {
		t.Errorf("%d attempts after giving up, want 6", n)
	}
}

// A Telegram channel posts sendMessage to the Bot API once per chat with
// the chat and the plain-text message, and reports Telegram's error
// without the bot token.
func TestTelegramRequestShape(t *testing.T) {
	f := newFixture(t)
	rc := newReceiver(t)
	rc.reply(http.StatusOK, `{"ok":true,"result":{}}`)
	f.svc.TelegramAPI = rc.URL
	f.svc.Client = func(bool) *http.Client { return rc.Client() }
	const token = "123456:ABCdefGhIJKlmnOPQrstUVwxyz0123456789"
	c := f.channel(store.Channel{Kind: store.ChannelTelegram, Name: "ops", ChatIDs: []string{"-1001", "@veilops"},
		SecretSealed: []byte(token)})

	got, err := f.svc.Test(f.ctx, c)
	if err != nil || len(got) != 2 || !got[0].OK() || !got[1].OK() {
		t.Fatalf("test = %+v, %v; want two deliveries", got, err)
	}
	chats := map[string]bool{}
	for _, r := range rc.requests() {
		var msg struct {
			ChatID string `json:"chat_id"`
			Text   string `json:"text"`
		}
		if err := json.Unmarshal(r.body, &msg); err != nil {
			t.Fatal(err)
		}
		if r.path != "/bot"+token+"/sendMessage" || r.header.Get("Content-Type") != "application/json" {
			t.Errorf("request to %s (%s), want POST /bot<token>/sendMessage as JSON", r.path, r.header.Get("Content-Type"))
		}
		if msg.Text != "Veil: Test notification from the Veil panel." {
			t.Errorf("text = %q", msg.Text)
		}
		chats[msg.ChatID] = true
	}
	if !chats["-1001"] || !chats["@veilops"] {
		t.Errorf("chats = %v, want both", chats)
	}

	rc.reply(http.StatusBadRequest, `{"ok":false,"description":"Bad Request: chat not found"}`)
	got, _ = f.svc.Test(f.ctx, c)
	if got[0].OK() || got[0].StatusCode != 400 || got[0].Error != "telegram: Bad Request: chat not found" {
		t.Errorf("failed attempt = %+v", got[0])
	}
	if strings.Contains(got[0].Error, token) {
		t.Error("the error holds the bot token")
	}
}
