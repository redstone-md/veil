package panel

import (
	"path/filepath"
	"testing"
)

// Scheduled snapshots go to --backup-dir, else to backups/ beside the
// panel's local state: the SQLite database, or on PostgreSQL the key.
func TestBackupDirDefaultsBesideTheState(t *testing.T) {
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{DB: "/var/lib/veil/panel.db", Secret: "/etc/veil/panel.key"}, filepath.Join("/var/lib/veil", "backups")},
		{Config{DB: "postgres://veil@db/veil", Secret: "/etc/veil/panel.key"}, filepath.Join("/etc/veil", "backups")},
		{Config{DB: "postgres://veil@db/veil", BackupDir: "/srv/backups"}, "/srv/backups"},
	} {
		if got := c.cfg.backupDir(); got != c.want {
			t.Errorf("%+v: backup dir %q, want %q", c.cfg, got, c.want)
		}
	}
}

// --ui-listen serves the admin password and private-key links as plain
// HTTP, so only a loopback address keeps them off the network.
func TestLoopbackListen(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true,
		"[::1]:8080":     true,
		"localhost:8080": true,
		":8080":          false,
		"0.0.0.0:8080":   false,
		"10.0.0.5:8080":  false,
		"panel:8080":     false,
		"bogus":          false,
	} {
		if got := loopbackListen(addr); got != want {
			t.Errorf("loopbackListen(%q) = %v, want %v", addr, got, want)
		}
	}
}
