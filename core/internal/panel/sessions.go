package panel

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

const (
	sessionCookie = "veil_panel"
	sessionTTL    = 12 * time.Hour
	// enrollTTL bounds a session that may only set up a second factor.
	enrollTTL = 15 * time.Minute
)

// Sessions live in the store, so every panel replica sharing a PostgreSQL
// database accepts a session any of them opened.

// openSession starts a session for admin with role at stage and returns
// its token.
func (p *Panel) openSession(ctx context.Context, admin string, role authz.Role, stage store.SessionStage) (string, error) {
	now, ttl := p.now(), sessionTTL
	if stage == store.StageEnroll {
		ttl = enrollTTL
	}
	return p.Store.OpenSession(ctx, admin, role, stage, now, now.Add(ttl))
}

// sessionOf returns the live session of the request's cookie and its token.
// A store failure counts as no session and is logged.
func (p *Panel) sessionOf(r *http.Request) (store.AdminSession, string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return store.AdminSession{}, "", false
	}
	ss, err := p.Store.Session(r.Context(), c.Value, p.now())
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) && r.Context().Err() == nil {
			p.logger().Error("look up admin session", "err", err)
		}
		return store.AdminSession{}, "", false
	}
	return ss, c.Value, true
}

func (p *Panel) hasSession(r *http.Request) bool {
	_, _, ok := p.sessionOf(r)
	return ok
}

// setSessionCookie hands the browser a session token, or clears it when
// token is empty.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	maxAge := int(sessionTTL / time.Second)
	if token == "" {
		maxAge = -1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
}
