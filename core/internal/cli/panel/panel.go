// Package panel wires the `veil panel` subcommands: running the central panel
// and managing its admin logins.
package panel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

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

func dbFlag(name string) cli.Flag {
	return &cli.StringFlag{Name: name, Usage: "Path to the panel database", Value: "/var/lib/veil/panel.db"}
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

// adminCmd builds `admin create` / `admin passwd`: both take an admin name and
// a password, from VEIL_ADMIN_PASSWORD or an interactive prompt.
func adminCmd(name, usage, prompt string, apply func(*store.Store, context.Context, string, string) error) *cli.Command {
	return &cli.Command{
		Name:  name,
		Usage: usage,
		Flags: []cli.Flag{dbFlag("db"), &cli.StringFlag{Name: "username", Required: true}},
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
