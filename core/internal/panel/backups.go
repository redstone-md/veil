package panel

import (
	"context"

	"github.com/redstone-md/veil/core/internal/panel/backup"
	"github.com/redstone-md/veil/core/internal/panel/notify"
)

// backups returns the panel's backup scheduler, writing into BackupDir.
func (p *Panel) backups() *backup.Scheduler {
	p.backupOnce.Do(func() {
		p.backup = &backup.Scheduler{
			Store: p.Store, Dir: p.BackupDir, Now: p.now, Logger: p.logger(),
			Failed: func(ctx context.Context, err error) {
				data := notify.BackupFailedData{Dir: p.BackupDir, Error: err.Error()}
				if nerr := p.notifications().Announce(ctx, notify.BackupFailed, data); nerr != nil {
					p.logger().Error("notify backup failure", "err", nerr)
				}
			},
		}
	})
	return p.backup
}
