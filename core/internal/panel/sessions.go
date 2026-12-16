package panel

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/authz"
)

const (
	sessionCookie = "veil_panel"
	sessionTTL    = 12 * time.Hour
)

// adminSession is one signed-in admin. The role is fixed for the session's life:
// changing an admin's role, disabling or removing them ends their sessions.
type adminSession struct {
	admin   string
	role    authz.Role
	expires time.Time
}

// sessions are the signed-in admins, held in memory: a panel restart signs
// everyone out, which is acceptable for a console of a few admins. The zero
// value is ready to use.
type sessions struct {
	mu      sync.Mutex
	byToken map[string]adminSession
}

// open starts a session for admin with role, valid until now+sessionTTL,
// and returns its token.
func (s *sessions) open(admin string, role authz.Role, now time.Time) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.byToken == nil {
		s.byToken = make(map[string]adminSession)
	}
	for t, ss := range s.byToken { // drop stale sessions so the map cannot grow forever
		if !now.Before(ss.expires) {
			delete(s.byToken, t)
		}
	}
	s.byToken[token] = adminSession{admin: admin, role: role, expires: now.Add(sessionTTL)}
	return token, nil
}

// get returns the live session token names.
func (s *sessions) get(token string, now time.Time) (adminSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss, ok := s.byToken[token]
	return ss, ok && now.Before(ss.expires)
}

func (s *sessions) close(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byToken, token)
}

// revoke ends every session of admin except the one whose token is keep.
func (s *sessions) revoke(admin, keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for t, ss := range s.byToken {
		if ss.admin == admin && t != keep {
			delete(s.byToken, t)
		}
	}
}

// sessionOf returns the live session of the request's cookie and its token.
func (p *Panel) sessionOf(r *http.Request) (adminSession, string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return adminSession{}, "", false
	}
	ss, ok := p.sessions.get(c.Value, p.now())
	return ss, c.Value, ok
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
