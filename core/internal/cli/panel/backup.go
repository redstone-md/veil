package panel

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"
	"golang.org/x/term"

	"github.com/redstone-md/veil/core/internal/panel/backup"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/pgdb"
	"github.com/redstone-md/veil/core/internal/sqlitedb"
)

// passphraseEnv gives the backup passphrase without a prompt, for scripts.
const passphraseEnv = "VEIL_BACKUP_PASSPHRASE"

// minPassphrase is the shortest passphrase --encrypt takes: it guards the
// whole database.
const minPassphrase = 12

func secretFlag() cli.Flag {
	return &cli.StringFlag{Name: "secret", Usage: "Path to the key that seals user keys at rest", Value: "/var/lib/veil/panel.key"}
}

// backupCmd is `backup`: a one-off snapshot of a running or stopped panel.
func backupCmd() *cli.Command {
	return &cli.Command{
		Name:  "backup",
		Usage: "Write a snapshot of the panel database to a file (the panel may keep running)",
		Flags: []cli.Flag{
			dbFlag("db"),
			secretFlag(),
			&cli.StringFlag{Name: "out", Usage: "Snapshot file to write, e.g. veil-panel.tar.gz", Required: true},
			&cli.BoolFlag{Name: "encrypt", Usage: "Encrypt the snapshot with a passphrase (prompted, or " + passphraseEnv + ")"},
			&cli.BoolFlag{Name: "include-key", Usage: "Also put the sealing key (--secret) in the snapshot: whoever has the file can read every user key"},
		},
		Action: runBackup,
	}
}

func runBackup(ctx context.Context, cmd *cli.Command) error {
	var o backup.Options
	if cmd.Bool("include-key") {
		key, err := os.ReadFile(cmd.String("secret"))
		if err != nil {
			return fmt.Errorf("--include-key: %w", err)
		}
		o.Key = key
		fmt.Fprintln(os.Stderr, "WARNING: the snapshot holds the panel's sealing key. Anyone with the file can unseal every user's private key. Keep it offline.")
		if !cmd.Bool("encrypt") {
			fmt.Fprintln(os.Stderr, "WARNING: the snapshot is not encrypted. Pass --encrypt to protect it with a passphrase.")
		}
	}
	if cmd.Bool("encrypt") {
		pass, err := readPassphrase(true)
		if err != nil {
			return err
		}
		o.Passphrase = pass
	}
	s, err := store.Open(cmd.String("db"))
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	out := cmd.String("out")
	m, err := backup.Create(ctx, s, out, o)
	if err != nil {
		return err
	}
	fmt.Printf("snapshot written to %s (schema %d, key included: %v, encrypted: %v)\n", out, m.SchemaVersion, m.HasKey, o.Passphrase != "")
	if s.Postgres() {
		fmt.Println("the snapshot is a SQLite copy of the PostgreSQL panel: restore it to a file with `veil panel restore`, then `veil panel migrate-db` copies it into PostgreSQL")
	}
	if !m.HasKey {
		fmt.Println("the sealing key is not in the snapshot: back up", cmd.String("secret"), "separately")
	}
	return nil
}

// restoreCmd is `restore`: it replaces a stopped panel's SQLite database
// with a snapshot.
func restoreCmd() *cli.Command {
	return &cli.Command{
		Name:  "restore",
		Usage: "Replace the panel's SQLite database with a snapshot (stop the panel first)",
		Flags: []cli.Flag{
			dbFlag("db"),
			secretFlag(),
			&cli.StringFlag{Name: "from", Usage: "Snapshot file to restore", Required: true},
			&cli.BoolFlag{Name: "force", Usage: "Replace an existing database, and a key file that differs from the snapshot's (both are kept as .bak files)"},
		},
		Action: runRestore,
	}
}

func runRestore(ctx context.Context, cmd *cli.Command) error {
	db := cmd.String("db")
	if pgdb.IsURL(db) {
		return errors.New("restore writes a SQLite database: restore into a file, then copy it into PostgreSQL with `veil panel migrate-db`")
	}
	o := backup.RestoreOptions{
		From: cmd.String("from"), DB: db, SecretPath: cmd.String("secret"), Force: cmd.Bool("force"),
		KnownSchema: store.SchemaVersion(), Passphrase: os.Getenv(passphraseEnv),
	}
	res, err := backup.Restore(ctx, o)
	if errors.Is(err, backup.ErrEncrypted) && o.Passphrase == "" {
		if o.Passphrase, err = readPassphrase(false); err != nil {
			return err
		}
		res, err = backup.Restore(ctx, o)
	}
	if err != nil {
		return err
	}
	// Opening the store migrates a snapshot from an older release.
	s, err := store.Open(db)
	if err != nil {
		return fmt.Errorf("open the restored database: %w", err)
	}
	if err := s.Close(); err != nil {
		return err
	}
	if err := checkIntegrity(ctx, db); err != nil {
		return err
	}
	fmt.Printf("restored the snapshot of %s (schema %d) into %s\n", res.Manifest.CreatedAt.Format("2006-01-02 15:04:05 MST"), res.Manifest.SchemaVersion, db)
	if res.Backup != "" {
		fmt.Println("the replaced database is kept at", res.Backup)
	}
	switch {
	case res.KeyWritten:
		fmt.Println("the snapshot's sealing key was written to", o.SecretPath)
	case !res.Manifest.HasKey:
		fmt.Println("the snapshot holds no key: the panel needs the panel.key it was taken with at", o.SecretPath)
	}
	return nil
}

// checkIntegrity runs SQLite's integrity check on the database at path.
func checkIntegrity(ctx context.Context, path string) error {
	db, err := sqlitedb.OpenReadOnly(path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return sqlitedb.IntegrityCheck(ctx, db)
}

// readPassphrase reads the backup passphrase from VEIL_BACKUP_PASSPHRASE or
// a prompt, asked twice when confirm is set.
func readPassphrase(confirm bool) (string, error) {
	pass := os.Getenv(passphraseEnv)
	if pass == "" {
		var err error
		if pass, err = prompt("Passphrase: "); err != nil {
			return "", err
		}
		if confirm {
			again, err := prompt("Repeat the passphrase: ")
			if err != nil {
				return "", err
			}
			if again != pass {
				return "", errors.New("the passphrases differ")
			}
		}
	}
	if confirm && len(pass) < minPassphrase {
		return "", fmt.Errorf("passphrase too short (>=%d)", minPassphrase)
	}
	return pass, nil
}

func prompt(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", fmt.Errorf("read passphrase: %w", err)
	}
	return string(b), nil
}
