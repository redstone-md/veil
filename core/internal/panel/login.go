package panel

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// isJSON reports whether the request declares an application/json body.
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// verifyPassword checks an admin's password within the bound on concurrent
// bcrypt comparisons. A client that gives up first gets ctx's error.
func (p *Panel) verifyPassword(ctx context.Context, username, password string) (store.Admin, error) {
	if !p.verifies.acquire(ctx) {
		return store.Admin{}, ctx.Err()
	}
	defer p.verifies.release()
	return p.Store.VerifyAdmin(ctx, username, password)
}

func (p *Panel) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	// The global pace goes first, so an attempt it refuses spends nothing of
	// its address's budget; one its address refuses returns the pace token.
	ctx, keys, now := r.Context(), addrKeys(clientIP(r)), p.now()
	turn, ok := p.pace.reserve(now)
	if !ok {
		refuseLogin(w)
		return
	}
	if !p.logins.take(keys, now) {
		p.pace.refund()
		refuseLogin(w)
		return
	}
	// Past the burst, wait for this attempt's turn; a client that gives up
	// returns its token.
	if !sleepCtx(ctx, turn) {
		p.pace.refund()
		return
	}
	admin, err := p.verifyPassword(ctx, req.Username, req.Password)
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		auditTarget(r, "admin", req.Username, "")
		auditEvent(r, actionLoginFailed)
		p.stats.loginFailures.Add(1)
		time.Sleep(failedLoginDelay)
		w.WriteHeader(http.StatusUnauthorized)
		return
	case ctx.Err() != nil:
		p.pace.refund()
		return
	case err != nil:
		// Not a guess, so it spends nothing of the pace.
		p.pace.refund()
		p.fail(w, "verify admin", err)
		return
	}
	p.pace.refund()
	p.logins.clear(keys)
	if err := p.Store.RecordAdminLogin(ctx, admin.Username, p.now()); err != nil {
		p.fail(w, "record admin login", err)
		return
	}
	token, err := p.openSession(ctx, admin.Username, admin.Role)
	if err != nil {
		p.fail(w, "open session", err)
		return
	}
	auditActor(r, admin.Username)
	auditTarget(r, "admin", admin.Username, "")
	p.auditLoginWorkspace(r, admin)
	setSessionCookie(w, r, token)
	w.WriteHeader(http.StatusNoContent)
}

func (p *Panel) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := p.Store.CloseSession(r.Context(), c.Value); err != nil {
			p.fail(w, "close session", err)
			return
		}
	}
	auditTarget(r, "admin", principalFrom(r.Context()).Admin, "")
	setSessionCookie(w, r, "")
	w.WriteHeader(http.StatusNoContent)
}
