package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
)

// DefaultTelegramAPI is the Telegram Bot API the panel calls.
const DefaultTelegramAPI = "https://api.telegram.org"

// maxAnswer is how much of an answer is read: enough for Telegram's error
// description. The rest is discarded.
const maxAnswer = 4 << 10

// errNotDelivered is an answer outside 2xx.
type errNotDelivered struct{ status int }

func (e errNotDelivered) Error() string { return "answered " + strconv.Itoa(e.status) }

// postWebhook sends an event body to url, signed with secret, and returns
// the status the endpoint answered.
func postWebhook(ctx context.Context, client *http.Client, url, secret, eventID, eventType string, body []byte, now time.Time) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	ts := now.Unix()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Veil-Webhook/"+buildinfo.Version)
	req.Header.Set(HeaderEvent, eventType)
	req.Header.Set(HeaderDelivery, eventID)
	req.Header.Set(HeaderTimestamp, strconv.FormatInt(ts, 10))
	req.Header.Set(HeaderSignature, Sign(secret, ts, body))
	resp, err := client.Do(req)
	if err != nil {
		return 0, plainError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, errNotDelivered{resp.StatusCode}
	}
	return resp.StatusCode, nil
}

// postTelegram sends text to chat through the Bot API at base with the bot
// token, and returns the status Telegram answered. Errors never carry the
// token, which is part of the request URL.
func postTelegram(ctx context.Context, client *http.Client, base, token, chat, text string) (int, error) {
	body, err := json.Marshal(map[string]any{"chat_id": chat, "text": text, "disable_web_page_preview": true})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return 0, errors.New("invalid Telegram API address")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return 0, plainError(err)
	}
	defer resp.Body.Close()
	var answer struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&answer)
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	switch {
	case resp.StatusCode == http.StatusOK && answer.OK:
		return resp.StatusCode, nil
	case answer.Description != "":
		return resp.StatusCode, fmt.Errorf("telegram: %s", answer.Description)
	default:
		return resp.StatusCode, errNotDelivered{resp.StatusCode}
	}
}

// plainError drops the request method and URL that net/http puts around a
// transport error: the URL of a Telegram call holds the bot token.
func plainError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return errors.New("timed out")
		}
		return ue.Err
	}
	return err
}
