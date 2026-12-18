package panel

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/panel/backup"
	"github.com/redstone-md/veil/core/internal/panel/notify"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// Panel is the central user registry that nodes join and poll. Secret seals
// user private keys at rest; Now and Logger default to time.Now and
// slog.Default when nil.
type Panel struct {
	Store  *store.Store
	Secret []byte
	Now    func() time.Time
	Logger *slog.Logger

	// PublicURL and PinSHA256 go into the join tokens handed to operators:
	// where nodes reach the panel, and the hex SHA-256 of its certificate's
	// public key (empty when the certificate chains to system roots).
	PublicURL string
	PinSHA256 string

	// ConsoleURL is where operators open the console (see ConsoleURLFor);
	// empty means PublicURL. Passkeys and OIDC sign-in are bound to it.
	ConsoleURL string

	// Notifier delivers webhooks and Telegram messages. When nil, the
	// first use builds one; fields left unset are filled from the panel.
	Notifier *notify.Service

	// BackupDir is where scheduled snapshots go; empty means a backups
	// directory next to the SQLite database.
	BackupDir string

	oidc       oidcCache
	notifyOnce sync.Once
	backupOnce sync.Once
	backup     *backup.Scheduler
	leading    atomic.Bool
	logins     loginLimiter
	verifies   verifySlots
	pace       failurePace
	rates      rateRing
	stats      panelStats
}

// now and logger are the panel's clock and logger: Now and Logger, or the
// system's when unset. Everything the panel runs reads them through these,
// the services it starts included.
func (p *Panel) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Panel) logger() *slog.Logger {
	if p.Logger != nil {
		return p.Logger
	}
	return slog.Default()
}

// notifications returns the panel's notification service.
func (p *Panel) notifications() *notify.Service {
	p.notifyOnce.Do(func() {
		if p.Notifier == nil {
			p.Notifier = &notify.Service{}
		}
		n := p.Notifier
		if n.Store == nil {
			n.Store = p.Store
		}
		if n.Open == nil {
			n.Open = func(sealed []byte) ([]byte, error) { return Unseal(p.Secret, sealed) }
		}
		if n.Now == nil {
			n.Now = p.now
		}
		if n.Logger == nil {
			n.Logger = p.logger()
		}
		if n.PanelVersion == "" {
			n.PanelVersion = buildinfo.Version
		}
	})
	return p.Notifier
}
