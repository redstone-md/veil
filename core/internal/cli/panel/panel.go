// Package panel wires the `veil panel` subcommands: running the central panel
// and managing its admin logins.
package panel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/redstone-md/veil/core/internal/panel"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

const (
	passwordEnv       = "VEIL_ADMIN_PASSWORD"
	minPasswordLength = 8
)

// Command returns the `veil panel` command tree.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "panel",
		Usage: "Run the central panel or manage its admin logins",
		Commands: []*cli.Command{
			serveCmd(),
			{
				Name:  "admin",
				Usage: "Manage panel admin logins",
				Commands: []*cli.Command{
					adminCmd("create", "Create an admin login", "Password: ", (*store.Store).CreateAdmin),
					adminCmd("passwd", "Change an admin login's password", "New password: ", (*store.Store).SetAdminPassword),
				},
			},
		},
	}
}

func dbFlag() cli.Flag {
	return &cli.StringFlag{Name: "db", Usage: "Path to the panel database", Value: "/var/lib/veil/panel.db"}
}

func serveCmd() *cli.Command {
	return &cli.Command{
		Name:  "serve",
		Usage: "Run the panel: node sync API, operator API and web UI",
		Flags: []cli.Flag{
			dbFlag(),
			&cli.StringFlag{Name: "secret", Usage: "Path to the key that seals user keys at rest", Value: "/var/lib/veil/panel.key"},
			&cli.StringFlag{Name: "listen", Usage: "Public HTTPS address", Value: ":443"},
			&cli.StringFlag{Name: "public-url", Usage: "HTTPS URL nodes reach the panel at, e.g. https://panel.example", Required: true},
			&cli.StringFlag{Name: "acme-email", Usage: "Get a Let's Encrypt certificate for the --public-url domain, registered to this email"},
			&cli.StringFlag{Name: "tls-cert", Usage: "TLS certificate file (with --tls-key)"},
			&cli.StringFlag{Name: "tls-key", Usage: "TLS private key file (with --tls-cert)"},
			&cli.StringFlag{Name: "ui-listen", Usage: "Serve the API and web UI only on this plain-HTTP address, e.g. 127.0.0.1:8080"},
		},
		Action: runServe,
	}
}

func runServe(ctx context.Context, cmd *cli.Command) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath, secretPath := cmd.String("db"), cmd.String("secret")
	// The secret and TLS key sit next to the database; the directory may not exist yet.
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o700); err != nil {
		return err
	}
	secret, err := panel.LoadOrCreateSecret(secretPath)
	if err != nil {
		return err
	}
	tlsCfg, pin, err := panel.LoadTLS(panel.TLSOptions{
		PublicURL:  cmd.String("public-url"),
		DBPath:     dbPath,
		SecretPath: secretPath,
		ACMEEmail:  cmd.String("acme-email"),
		CertFile:   cmd.String("tls-cert"),
		KeyFile:    cmd.String("tls-key"),
	})
	if err != nil {
		return err
	}
	if pin != "" {
		slog.Info("self-signed certificate; nodes pin this key", "pin_sha256", pin)
	}

	s, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()

	p := &panel.Panel{Store: s, Secret: secret, PublicURL: cmd.String("public-url"), PinSHA256: pin}
	if ui := cmd.String("ui-listen"); ui != "" && !loopbackListen(ui) {
		slog.Warn("--ui-listen is not a loopback address: the web interface, the admin password and users' links travel as plain HTTP to anyone who can reach it",
			"ui_listen", ui, "hint", "use 127.0.0.1:8080 and an SSH forward or a tailnet")
	}
	slog.Info("panel listening", "listen", cmd.String("listen"), "ui_listen", cmd.String("ui-listen"))
	return p.Serve(ctx, panel.WebAssets(), panel.ServeOptions{
		Listen:   cmd.String("listen"),
		UIListen: cmd.String("ui-listen"),
		TLS:      tlsCfg,
	})
}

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

// adminCmd builds `admin create` / `admin passwd`: both take an admin name and
// a password, from VEIL_ADMIN_PASSWORD or an interactive prompt.
func adminCmd(name, usage, prompt string, apply func(*store.Store, context.Context, string, string) error) *cli.Command {
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: []cli.Flag{dbFlag(), &cli.StringFlag{Name: "username", Required: true}},
		Action: func(ctx context.Context, cmd *cli.Command) error {
			pw, err := readPassword(prompt)
			if err != nil {
				return err
			}
			s, err := store.Open(cmd.String("db"))
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			if err := apply(s, ctx, cmd.String("username"), pw); err != nil {
				return err
			}
			fmt.Printf("admin %q: done\n", cmd.String("username"))
			return nil
		},
	}
}

func readPassword(prompt string) (string, error) {
	pw := os.Getenv(passwordEnv)
	if pw == "" {
		fmt.Print(prompt)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return "", fmt.Errorf("read password: %w", err)
		}
		pw = string(b)
	}
	if len(pw) < minPasswordLength {
		return "", errors.New("password too short (>=8)")
	}
	return pw, nil
}
