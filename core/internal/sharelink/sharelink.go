// Package sharelink encodes and decodes the `veil://` URI scheme
// used to distribute client configurations as a single shareable
// string (paste, QR code, email link).
//
// Wire format:
//
//	veil://<base64url-no-pad>(<json-encoded ClientConfig>)
//
// JSON is chosen over YAML because it round-trips deterministically
// and is the native format of every consuming language. The base64
// alphabet is URL-safe (RFC 4648 §5) and unpadded so the resulting
// link is robust against URL escaping.
//
// A link describes how to reach a server and carries the user's key,
// nothing else: routing, the SOCKS listener, the key file, decoy and
// mimicry are the client's own settings. They are dropped in both
// directions, so a link can neither leak them nor impose them.
package sharelink

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/redstone-md/veil/core/internal/config"
)

// Scheme is the URI prefix.
const Scheme = "veil://"

// ErrOldFormat: the link is one admin panels before v0.2.1 issued,
// veil://<transport>?addr=…, which no client reads. Its text is for the
// user; the mobile app's link check says the same.
var ErrOldFormat = errors.New("this is an old-format link; ask for a new one")

// Encode produces a shareable veil:// link from a ClientConfig.
func Encode(c *config.ClientConfig) (string, error) {
	if c == nil {
		return "", errors.New("sharelink: nil config")
	}
	shared := serverOnly(c)
	body, err := json.Marshal(&shared)
	if err != nil {
		return "", fmt.Errorf("sharelink: marshal: %w", err)
	}
	return Scheme + base64.RawURLEncoding.EncodeToString(body), nil
}

// Decode parses a veil:// link back into a ClientConfig. The
// returned config is NOT validated; callers should run cfg.Validate
// before using it.
func Decode(link string) (*config.ClientConfig, error) {
	if !strings.HasPrefix(link, Scheme) {
		return nil, fmt.Errorf("sharelink: missing %q prefix", Scheme)
	}
	body := strings.TrimPrefix(link, Scheme)
	if strings.Contains(body, "?") {
		return nil, ErrOldFormat
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, fmt.Errorf("sharelink: base64: %w", err)
	}
	var cfg config.ClientConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("sharelink: json: %w", err)
	}
	shared := serverOnly(&cfg)
	return &shared, nil
}

// serverOnly is the part of c a link carries: the server's endpoints
// and key (or the nodes' of a multi-node link), and the user's inline key.
func serverOnly(c *config.ClientConfig) config.ClientConfig {
	return config.ClientConfig{
		Servers:            c.Servers,
		Nodes:              c.Nodes,
		ServerStaticKeyB64: c.ServerStaticKeyB64,
		StaticKeyInlineB64: c.StaticKeyInlineB64,
	}
}
