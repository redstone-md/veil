package panel

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"mime"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

const (
	sessionCookie = "veil_panel"
	sessionTTL    = 12 * time.Hour
)

// failedLoginDelay slows password guessing; a variable so tests can skip it.
var failedLoginDelay = time.Second

// Sign-in attempts allowed per loginWindow, from one address and in all.
const (
	loginWindow        = time.Minute
	loginAttemptsPerIP = 5
	loginAttemptsTotal = 20
)

// loginLimiter bounds sign-in attempts over the last loginWindow, per client
// address and in total. An attempt over either limit is refused before the
// password is checked, which bounds guessing in parallel and the bcrypt work
// it costs, so a flood cannot starve node sync. A flood also delays the
// operator's own sign-in by up to a window. A successful sign-in clears its
// address's count. The zero value is ready to use.
type loginLimiter struct {
	mu   sync.Mutex
	byIP map[string][]time.Time
	all  []time.Time
}

// take records an attempt from ip at now, or reports false when either
// limit is reached.
func (l *loginLimiter) take(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginWindow)
	l.all = since(l.all, cutoff)
	for addr, ts := range l.byIP {
		if ts = since(ts, cutoff); len(ts) == 0 {
			delete(l.byIP, addr)
		} else {
			l.byIP[addr] = ts
		}
	}
	if len(l.all) >= loginAttemptsTotal || len(l.byIP[ip]) >= loginAttemptsPerIP {
		return false
	}
	if l.byIP == nil {
		l.byIP = make(map[string][]time.Time)
	}
	l.byIP[ip] = append(l.byIP[ip], now)
	l.all = append(l.all, now)
	return true
}

// clear forgets ip's attempts after it signed in.
func (l *loginLimiter) clear(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byIP, ip)
}

// since drops the times at or before cutoff from ts, which is in order.
func since(ts []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(ts) && !ts[i].After(cutoff) {
		i++
	}
	return ts[i:]
}

// clientIP is the address a request came from, without its port.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sessions are the signed-in operators, held in memory: a panel restart signs
// everyone out, which is acceptable for a single-operator console. The zero
// value is ready to use.
type sessions struct {
	mu      sync.Mutex
	expires map[string]time.Time // token -> expiry
}

// open starts a session valid until now+sessionTTL and returns its token.
func (s *sessions) open(now time.Time) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.expires == nil {
		s.expires = make(map[string]time.Time)
	}
	for t, exp := range s.expires { // drop stale sessions so the map cannot grow forever
		if !now.Before(exp) {
			delete(s.expires, t)
		}
	}
	s.expires[token] = now.Add(sessionTTL)
	return token, nil
}

// valid reports whether token names a live session.
func (s *sessions) valid(token string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	exp, ok := s.expires[token]
	return ok && now.Before(exp)
}

func (s *sessions) close(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.expires, token)
}

func (p *Panel) hasSession(r *http.Request) bool {
	c, err := r.Cookie(sessionCookie)
	return err == nil && p.sessions.valid(c.Value, p.now())
}

// isJSON reports whether the request declares an application/json body.
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

func (p *Panel) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	ip := clientIP(r)
	if !p.logins.take(ip, p.now()) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow/time.Second)))
		writeError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in a minute.")
		return
	}
	err := p.Store.VerifyAdmin(r.Context(), req.Username, req.Password)
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		time.Sleep(failedLoginDelay)
		w.WriteHeader(http.StatusUnauthorized)
		return
	case err != nil:
		p.fail(w, "verify admin", err)
		return
	}
	p.logins.clear(ip)
	token, err := p.sessions.open(p.now())
	if err != nil {
		p.fail(w, "open session", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL / time.Second),
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (p *Panel) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		p.sessions.close(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}
