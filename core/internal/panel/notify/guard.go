package notify

import (
	"net"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/forward"
)

// requestTimeout bounds one delivery, from dialing to the end of the answer.
const requestTimeout = 10 * time.Second

// newClient returns the HTTP client deliveries use. Unless allowPrivate,
// it dials public addresses only (forward.PublicOnly), checked on the
// address each connection goes to, so a name that resolves to an internal
// address, or is changed to one between checks, is refused too. It ignores proxy settings, which would
// put the proxy's address under the guard instead of the destination's, and
// does not follow redirects, so an answer cannot send the panel elsewhere.
func newClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: requestTimeout}
	if !allowPrivate {
		dialer.Control = forward.PublicOnly
	}
	return &http.Client{
		Timeout: requestTimeout,
		Transport: &http.Transport{
			DialContext:         dialer.DialContext,
			ForceAttemptHTTP2:   true,
			TLSHandshakeTimeout: requestTimeout,
			MaxIdleConns:        16,
			IdleConnTimeout:     90 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
