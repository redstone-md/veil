package panelsync

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

const tokenPrefix = "vjt1."

// JoinToken is what the operator copies from the panel to a new node.
// PinSHA256 is the hex SHA-256 of the panel's certificate public key (SPKI);
// empty means the panel is verified against system roots.
type JoinToken struct {
	URL       string `json:"u"`
	PinSHA256 string `json:"p,omitempty"`
	Secret    string `json:"s"`
}

// Encode renders the token as "vjt1." + base64url(JSON).
func (t JoinToken) Encode() string {
	b, _ := json.Marshal(t) // plain strings cannot fail to marshal
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// DecodeJoinToken parses a string produced by Encode.
func DecodeJoinToken(s string) (JoinToken, error) {
	body, ok := strings.CutPrefix(strings.TrimSpace(s), tokenPrefix)
	if !ok {
		return JoinToken{}, errors.New("join token: missing vjt1. prefix")
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return JoinToken{}, fmt.Errorf("join token: %w", err)
	}
	var t JoinToken
	if err := json.Unmarshal(raw, &t); err != nil {
		return JoinToken{}, fmt.Errorf("join token: %w", err)
	}
	if t.URL == "" || t.Secret == "" {
		return JoinToken{}, errors.New("join token: url and secret are required")
	}
	return t, nil
}
