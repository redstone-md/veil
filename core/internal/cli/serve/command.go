package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/urfave/cli/v3"
)

// Command returns the `veil serve` cli.Command.
func Command() *cli.Command {
	return &cli.Command{
		Name:  "serve",
		Usage: "Run a Veil server",
		Flags: append([]cli.Flag{
			&cli.StringFlag{
				Name:     "config",
				Aliases:  []string{"c"},
				Usage:    "Path to the server YAML configuration file",
				Required: true,
			},
			&cli.StringFlag{
				Name:    "join",
				Usage:   "Join token from a panel. Used when the node has no panel_credential_path file yet, when it names another panel, or when the panel refuses the saved credential; ignored otherwise",
				Sources: cli.EnvVars("VEIL_JOIN_TOKEN"),
			},
		}, panelFlags()...),
		Action: func(ctx context.Context, cmd *cli.Command) error {
			keepLogsInJournal()
			// Found before an update can replace the binary under it.
			exe, exeErr := os.Executable()
			err := run(ctx, cmd.String("config"), cmd.String("join"), embeddedConfig(cmd))
			if !errors.Is(err, errRestart) {
				return err
			}
			if exeErr != nil {
				return fmt.Errorf("restart: %w", exeErr)
			}
			slog.Info("restarting on the panel's command")
			return reexec(exe)
		},
	}
}
