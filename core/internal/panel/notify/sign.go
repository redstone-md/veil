package notify

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
)

// Webhook request headers.
const (
	HeaderEvent     = "Veil-Event"
	HeaderDelivery  = "Veil-Delivery"
	HeaderTimestamp = "Veil-Timestamp"
	HeaderSignature = "Veil-Signature"
)

// secretPrefix starts every webhook signing secret, so one is easy to
// recognise in a config file or a leak scanner.
const secretPrefix = "whsec_"

// NewSecret returns a random webhook signing secret.
func NewSecret() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("notify: generate secret: %w", err)
	}
	return secretPrefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// Sign returns the Veil-Signature header value for body sent at timestamp
// (unix seconds): "v1=" and the hex HMAC-SHA256, keyed with the secret as
// given to the receiver, of the timestamp, a dot and the body.
func Sign(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return "v1=" + hex.EncodeToString(mac.Sum(nil))
}
