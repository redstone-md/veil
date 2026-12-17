package panel

import (
	"context"
	"fmt"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// breakGlassCmds are the `admin` subcommands for an operator locked out of
// the console: they work on the database directly, on the panel host.
func breakGlassCmds() []*cli.Command {
	return []*cli.Command{
		{
			Name:  "allow-password-login",
			Usage: "Turn password sign-in back on, when passkeys or the identity provider no longer work",
			Flags: []cli.Flag{dbFlag("db")},
			Action: func(ctx context.Context, cmd *cli.Command) error {
				return withStore(cmd, func(s *store.Store) (string, error) {
					return "password sign-in: on", s.AllowPasswordLogin(ctx)
				})
			},
		},
		{
			Name:  "reset-2fa",
			Usage: "Remove an admin's authenticator app, recovery codes and passkeys, and sign them out",
			Flags: []cli.Flag{dbFlag("db"), &cli.StringFlag{Name: "username", Required: true}},
			Action: func(ctx context.Context, cmd *cli.Command) error {
				name := cmd.String("username")
				return withStore(cmd, func(s *store.Store) (string, error) {
					if _, err := s.GetAdmin(ctx, name); err != nil {
						return "", fmt.Errorf("admin %q: %w", name, err)
					}
					if err := s.ResetSecondFactors(ctx, name, store.PasswordlessGuard{}); err != nil {
						return "", err
					}
					return fmt.Sprintf("admin %q: two-step verification reset", name), s.RevokeSessions(ctx, name, "")
				})
			},
		},
	}
}

// withStore opens the database named by --db, runs fn and prints what it
// reports.
func withStore(cmd *cli.Command, fn func(*store.Store) (string, error)) error {
	s, err := store.Open(cmd.String("db"))
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	msg, err := fn(s)
	if err != nil {
		return err
	}
	fmt.Println(msg)
	return nil
}
