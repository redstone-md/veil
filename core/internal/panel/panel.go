package panel

import (
	"log/slog"
	"time"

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

	sessions sessions
	logins   loginLimiter
	verifies verifySlots
	pace     failurePace
	rates    rateRing
	stats    panelStats
}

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
