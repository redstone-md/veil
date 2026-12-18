package panel

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"

	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// migrateDBCmd is `migrate-db`: it copies a stopped panel's SQLite
// database into an empty PostgreSQL one that no panel runs on.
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
	// The source is read as it is, under its exclusive lock: never migrated
	// or written, and not while a panel uses it.
	src, err := store.OpenSource(ctx, from)
	switch {
	case errors.Is(err, sqlitedb.ErrInUse):
		return fmt.Errorf("--from: %s is open in a running panel; stop the panel first", from)
	case errors.Is(err, store.ErrSchemaVersion):
		return fmt.Errorf("--from: %w; for an older database start this panel version on it once and stop it, "+
			"for a newer one use the panel version that wrote it", err)
	case err != nil:
		return err
	}
	defer func() { _ = src.Close() }()
	// The target is locked out of every replica before it is migrated, and
	// stays so until the copy is done.
	dst, release, err := store.OpenLockedOut(ctx, to)
	switch {
	case errors.Is(err, store.ErrReplicaRunning):
		return fmt.Errorf("--to: a panel is running on %s; stop every panel that uses it first", pgdb.Redact(to))
	case err != nil:
		return err
	}
	defer func() { _ = dst.Close() }()
	defer release()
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
