// Package panel wires the `veil panel` subcommands: running the central panel,
// managing its admin logins, backing up and restoring its database and
// moving it to PostgreSQL.
package panel

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

const passwordEnv = "VEIL_ADMIN_PASSWORD"

// Command returns the `veil panel` command tree.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "panel",
		Usage: "Run the central panel, manage its admin logins, back up or move its database",
		Commands: []*cli.Command{
			serveCmd(),
			migrateDBCmd(),
			backupCmd(),
			restoreCmd(),
			{
				Name:  "admin",
				Usage: "Manage panel admin logins",
				Commands: append([]*cli.Command{
					adminCreateCmd(),
					adminCmd("passwd", "Change an admin login's password", "New password: ", nil, setPassword),
				}, breakGlassCmds()...),
			},
		},
	}
}

// dbEnv names the database from the environment, which keeps a
// PostgreSQL password out of the process list.
const dbEnv = "VEIL_PANEL_DB"

func dbFlag(name string) cli.Flag {
	return &cli.StringFlag{
		Name:    name,
		Usage:   "Panel database: a SQLite file path, or a postgres:// URL that several panels share",
		Value:   "/var/lib/veil/panel.db",
		Sources: cli.EnvVars(dbEnv),
	}
}

func serveCmd() *cli.Command {
	return &cli.Command{
		Name:   "serve",
		Usage:  "Run the panel: node sync API, operator API and web UI",
		Flags:  Flags("", ":443"),
		Action: runServe,
	}
}

func runServe(ctx context.Context, cmd *cli.Command) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	rt, err := Open(ctx, ConfigFrom(cmd, ""))
	if err != nil {
		return err
	}
	defer func() { _ = rt.Close() }()
	return rt.Serve(ctx)
}

// adminAction applies an admin command to the store once the password is
// read, and returns what to report.
type adminAction func(ctx context.Context, s *store.Store, cmd *cli.Command, username, password string) (string, error)

// adminCmd builds an admin subcommand: it takes an admin name and a
// password, from VEIL_ADMIN_PASSWORD or an interactive prompt.
func adminCmd(name, usage, prompt string, extra []cli.Flag, apply adminAction) *cli.Command {
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: append([]cli.Flag{dbFlag("db"), &cli.StringFlag{Name: "username", Required: true}}, extra...),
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
			msg, err := apply(ctx, s, cmd, cmd.String("username"), pw)
			if err != nil {
				return err
			}
			fmt.Println(msg)
			return nil
		},
	}
}

// adminCreateCmd is `admin create`. Without --role the first admin is an
// owner and later ones are admins, so a script that adds staff never hands
// out the owner role by accident.
func adminCreateCmd() *cli.Command {
	roleFlag := &cli.StringFlag{
		Name:  "role",
		Usage: "Role: owner, admin, operator, viewer or billing (default: owner for the first admin, admin after)",
	}
	return adminCmd("create", "Create an admin login", "Password: ", []cli.Flag{roleFlag},
		func(ctx context.Context, s *store.Store, cmd *cli.Command, username, pw string) (string, error) {
			role, err := createRole(ctx, s, cmd.String("role"))
			if err != nil {
				return "", err
			}
			if err := s.CreateAdmin(ctx, username, pw, role); err != nil {
				return "", err
			}
			return fmt.Sprintf("admin %q (%s): created", username, role), nil
		})
}

// createRole is the role a new admin gets: the one asked for, or the
// default for the store's state.
func createRole(ctx context.Context, s *store.Store, asked string) (authz.Role, error) {
	if asked != "" {
		if role := authz.Role(asked); role.Valid() {
			return role, nil
		}
		return "", fmt.Errorf("unknown role %q: use owner, admin, operator, viewer or billing", asked)
	}
	exists, err := s.HasAdmin(ctx)
	if err != nil {
		return "", err
	}
	if exists {
		return authz.RoleAdmin, nil
	}
	return authz.RoleOwner, nil
}

func setPassword(ctx context.Context, s *store.Store, _ *cli.Command, username, pw string) (string, error) {
	if err := s.SetAdminPassword(ctx, username, pw); err != nil {
		return "", err
	}
	return fmt.Sprintf("admin %q: password changed", username), nil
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
	if len(pw) < store.MinPasswordLength {
		return "", fmt.Errorf("password too short (>=%d)", store.MinPasswordLength)
	}
	return pw, nil
}
