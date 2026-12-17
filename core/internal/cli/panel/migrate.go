package panel

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb"
)

// migrateDBCmd is `migrate-db`: it copies a stopped panel's SQLite
// database into an empty PostgreSQL one.
func migrateDBCmd() *cli.Command {
	return &cli.Command{
		Name:  "migrate-db",
		Usage: "Copy a panel's SQLite database into an empty PostgreSQL database (stop the panel first)",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "from", Usage: "Path to the SQLite panel database", Required: true},
			&cli.StringFlag{Name: "to", Usage: "postgres:// URL of the target database", Required: true, Sources: cli.EnvVars("VEIL_PANEL_DB_TARGET")},
		},
		Action: runMigrateDB,
	}
}

func runMigrateDB(ctx context.Context, cmd *cli.Command) error {
	from, to := cmd.String("from"), cmd.String("to")
	if !pgdb.IsURL(to) {
		return errors.New("--to must be a postgres:// URL")
	}
	// Opening a missing path would create an empty panel and copy nothing.
	if _, err := os.Stat(from); err != nil {
		return fmt.Errorf("--from: %w", err)
	}
	src, err := store.Open(from)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := store.Open(to)
	if err != nil {
		return err
	}
	defer func() { _ = dst.Close() }()
	counts, err := store.Copy(ctx, src, dst)
	if err != nil {
		return err
	}
	var total int64
	for _, c := range counts {
		fmt.Printf("%-18s %d\n", c.Table, c.Rows)
		total += c.Rows
	}
	fmt.Printf("copied %d rows into %s; row counts verified\n", total, pgdb.Redact(to))
	return nil
}
