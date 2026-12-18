package panel

import (
	"context"
	"path/filepath"

	"github.com/redstone-md/veil/core/internal/panel/backup"
	"github.com/redstone-md/veil/core/internal/panel/notify"
)

// backups returns the panel's backup scheduler, writing into BackupDir or
// the backups directory beside the SQLite database.
func (p *Panel) backups() *backup.Scheduler {
	p.backupOnce.Do(func() {
		dir := p.BackupDir
		if dir == "" && p.Store.Path() != "" {
			dir = filepath.Join(filepath.Dir(p.Store.Path()), "backups")
		}
		p.backup = &backup.Scheduler{
			Store: p.Store, Dir: dir, Now: p.now, Logger: p.logger(),
			Failed: func(ctx context.Context, err error) {
				data := notify.BackupFailedData{Dir: dir, Error: err.Error()}
				if nerr := p.notifications().Announce(ctx, notify.BackupFailed, data); nerr != nil {
					p.logger().Error("notify backup failure", "err", nerr)
				}
			},
		}
	})
	return p.backup
}
