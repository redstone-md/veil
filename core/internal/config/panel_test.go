package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeServerYAML(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A server running the panel needs only its transports and key: the user
// database and the panel credential go beside the key, and a transport's
// domain names the host clients reach.
func TestPanelServerDefaultsItsState(t *testing.T) {
	path := writeServerYAML(t, `
transports:
  - type: wss
    listen: ":443"
    domain: vpn.example.net
static_key_path: /var/lib/veil/server.key
`)
	cfg, err := LoadPanelServer(path)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir("/var/lib/veil/server.key")
	if cfg.UserDBPath != filepath.Join(dir, "users.db") || cfg.PanelCredentialPath != filepath.Join(dir, "panel.json") ||
		cfg.PublicHost != "vpn.example.net" {
		t.Fatalf("got user_db_path %q, panel_credential_path %q, public_host %q",
			cfg.UserDBPath, cfg.PanelCredentialPath, cfg.PublicHost)
	}
	if _, err := LoadServer(path); err == nil {
		t.Fatal("a server without the panel loaded with no user source")
	}
}

// What the operator set wins, and keys in authorized_keys_path are not
// silently swapped for an empty user database.
func TestPanelServerKeepsWhatIsSet(t *testing.T) {
	cfg, err := LoadPanelServer(writeServerYAML(t, `
transports:
  - type: quic
    listen: ":443"
static_key_path: /var/lib/veil/server.key
authorized_keys_path: /etc/veil/authorized_keys
panel_credential_path: /srv/panel.json
public_host: 203.0.113.7
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.UserDBPath != "" || cfg.PanelCredentialPath != "/srv/panel.json" || cfg.PublicHost != "203.0.113.7" {
		t.Fatalf("got %q, %q, %q", cfg.UserDBPath, cfg.PanelCredentialPath, cfg.PublicHost)
	}
}
