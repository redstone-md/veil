package panel

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/panel"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb"
)

// Config is what running a panel takes, from `veil panel serve` flags or the
// `--panel-*` flags of `veil serve --panel`.
type Config struct {
	DB, Secret, Listen, UIListen string
	UIURL                        string
	BackupDir                    string
	PublicURL                    string
	ACMEEmail, TLSCert, TLSKey   string
	PublicMetrics                bool
}

// Flags declares the panel flags, each name led by prefix. Only an unprefixed
// set requires --public-url: an embedded panel can derive it.
func Flags(prefix, listen string) []cli.Flag {
	return []cli.Flag{
		dbFlag(prefix + "db"),
		&cli.StringFlag{Name: prefix + "secret", Usage: "Path to the key that seals user keys at rest", Value: "/var/lib/veil/panel.key"},
		&cli.StringFlag{Name: prefix + "listen", Usage: "Public HTTPS address", Value: listen},
		&cli.StringFlag{Name: prefix + "public-url", Usage: "HTTPS URL nodes reach the panel at, e.g. https://panel.example", Required: prefix == ""},
		&cli.StringFlag{Name: prefix + "acme-email", Usage: "Get a Let's Encrypt certificate for the public URL's domain, registered to this email"},
		&cli.StringFlag{Name: prefix + "tls-cert", Usage: "TLS certificate file (with the TLS key)"},
		&cli.StringFlag{Name: prefix + "tls-key", Usage: "TLS private key file (with the TLS certificate)"},
		&cli.StringFlag{Name: prefix + "ui-listen", Usage: "Serve the API and web UI only on this plain-HTTP address, e.g. 127.0.0.1:8080"},
		&cli.StringFlag{Name: prefix + "ui-url", Usage: "URL operators open the console at, when a reverse proxy serves it, e.g. https://admin.example; passkeys and OIDC sign-in are bound to it"},
		&cli.StringFlag{Name: prefix + "backup-dir", Usage: "Directory for scheduled snapshots (default: backups/ next to a SQLite database, else next to the secret); with several PostgreSQL replicas, point it at storage they share"},
		&cli.BoolFlag{Name: prefix + "public-metrics", Usage: "With --" + prefix + "ui-listen, also serve /metrics on the public address (a metrics:read token is still required)"},
	}
}

// ConfigFrom reads the flags Flags(prefix, ...) declared.
func ConfigFrom(cmd *cli.Command, prefix string) Config {
	return Config{
		DB:        cmd.String(prefix + "db"),
		Secret:    cmd.String(prefix + "secret"),
		Listen:    cmd.String(prefix + "listen"),
		UIListen:  cmd.String(prefix + "ui-listen"),
		UIURL:     cmd.String(prefix + "ui-url"),
		BackupDir: cmd.String(prefix + "backup-dir"),
		PublicURL: cmd.String(prefix + "public-url"),
		ACMEEmail: cmd.String(prefix + "acme-email"),
		TLSCert:   cmd.String(prefix + "tls-cert"),
		TLSKey:    cmd.String(prefix + "tls-key"),

		PublicMetrics: cmd.Bool(prefix + "public-metrics"),
	}
}

// stateFile is a file in the directory that holds the panel's local state
// (the ACME cache): next to a SQLite database, else next to the secret.
func (c Config) stateFile() string {
	if pgdb.IsURL(c.DB) {
		return c.Secret
	}
	return c.DB
}

// backupDir is where scheduled snapshots go: --backup-dir, else backups/
// beside the panel's local state.
func (c Config) backupDir() string {
	if c.BackupDir != "" {
		return c.BackupDir
	}
	return filepath.Join(filepath.Dir(c.stateFile()), "backups")
}

// displayDB is the database dsn names as it may be logged: a PostgreSQL
// URL without its password.
func displayDB(dsn string) string {
	if pgdb.IsURL(dsn) {
		return pgdb.Redact(dsn)
	}
	return dsn
}

// Runtime is an opened panel, ready to serve.
type Runtime struct {
	Panel *panel.Panel
	Store *store.Store
	opts  panel.ServeOptions
}

// Open prepares a panel: its state directory, sealing secret, certificate and
// database. It logs the certificate pin and warns about an exposed plain-HTTP
// UI and about a database without an admin login.
func Open(ctx context.Context, c Config) (*Runtime, error) {
	// The secret and TLS key sit next to the database; the directory may not exist yet.
	if err := os.MkdirAll(filepath.Dir(c.Secret), 0o700); err != nil {
		return nil, err
	}
	secret, err := panel.LoadOrCreateSecret(c.Secret)
	if err != nil {
		return nil, err
	}
	tlsCfg, pin, err := panel.LoadTLS(panel.TLSOptions{
		PublicURL:  c.PublicURL,
		DBPath:     c.stateFile(),
		SecretPath: c.Secret,
		ACMEEmail:  c.ACMEEmail,
		CertFile:   c.TLSCert,
		KeyFile:    c.TLSKey,
	})
	if err != nil {
		return nil, err
	}
	if pin != "" {
		slog.Info("self-signed certificate; nodes pin this key", "pin_sha256", pin)
	}
	s, err := store.Open(c.DB)
	if err != nil {
		return nil, err
	}
	if ok, err := s.HasAdmin(ctx); err != nil {
		_ = s.Close()
		return nil, err
	} else if !ok {
		slog.Warn("the panel has no admin login yet; create one to sign in",
			"command", "veil panel admin create --db "+displayDB(c.DB)+" --username admin")
	}
	if c.UIListen != "" && !loopbackListen(c.UIListen) {
		slog.Warn("the UI listen address is not a loopback address: the web interface, the admin password and users' links travel as plain HTTP to anyone who can reach it",
			"ui_listen", c.UIListen, "hint", "use 127.0.0.1:8080 and an SSH forward or a tailnet")
	}
	return &Runtime{
		Panel: &panel.Panel{Store: s, Secret: secret, PublicURL: c.PublicURL, PinSHA256: pin, BackupDir: c.backupDir(),
			ConsoleURL: panel.ConsoleURLFor(c.UIURL, c.PublicURL, c.UIListen)},
		Store: s,
		opts:  panel.ServeOptions{Listen: c.Listen, UIListen: c.UIListen, TLS: tlsCfg, PublicMetrics: c.PublicMetrics},
	}, nil
}

// Serve runs the panel until ctx is done.
func (r *Runtime) Serve(ctx context.Context) error {
	slog.Info("panel listening", "listen", r.opts.Listen, "ui_listen", r.opts.UIListen, "public_url", r.Panel.PublicURL)
	return r.Panel.Serve(ctx, panel.WebAssets(), r.opts)
}

// Close closes the panel database.
func (r *Runtime) Close() error { return r.Store.Close() }

// loopbackListen reports whether a listen address only accepts connections
// from this host.
func loopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
