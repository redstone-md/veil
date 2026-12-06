package panel

import (
	"context"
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

// Sign-in attempts allowed from one address per loginWindow.
const (
	loginWindow        = time.Minute
	loginAttemptsPerIP = 5
)

// loginLimiter bounds sign-in attempts from one address over the last
// loginWindow; an IPv6 address counts as its /64, which one host usually
// holds whole. An attempt over the limit is refused before the password is
// checked. There is deliberately no global cap, which would let a flood lock
// the operator out; verifySlots bounds the CPU instead. A successful sign-in
// clears its address's count. The zero value is ready to use.
type loginLimiter struct {
	mu     sync.Mutex
	byAddr map[string][]time.Time
}

// take records an attempt from addr at now, or reports false when addr has
// reached the limit.
func (l *loginLimiter) take(addr string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginWindow)
	for a, ts := range l.byAddr {
		if ts = since(ts, cutoff); len(ts) == 0 {
			delete(l.byAddr, a)
		} else {
			l.byAddr[a] = ts
		}
	}
	if len(l.byAddr[addr]) >= loginAttemptsPerIP {
		return false
	}
	if l.byAddr == nil {
		l.byAddr = make(map[string][]time.Time)
	}
	l.byAddr[addr] = append(l.byAddr[addr], now)
	return true
}

// clear forgets addr's attempts after it signed in.
func (l *loginLimiter) clear(addr string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byAddr, addr)
}

// since drops the times at or before cutoff from ts, which is in order.
func since(ts []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(ts) && !ts[i].After(cutoff) {
		i++
	}
	return ts[i:]
}

// maxConcurrentVerifies bounds the password checks running at once. Each
// is a bcrypt comparison, so a flood of sign-ins from many addresses costs
// at most this many cores and leaves room for node sync.
const maxConcurrentVerifies = 4

// verifySlots is a semaphore of maxConcurrentVerifies slots. The zero value
// is ready to use.
type verifySlots struct {
	once  sync.Once
	slots chan struct{}
}

// acquire waits for a slot, or reports false when ctx ends first.
func (v *verifySlots) acquire(ctx context.Context) bool {
	v.once.Do(func() { v.slots = make(chan struct{}, maxConcurrentVerifies) })
	select {
	case v.slots <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// release frees a slot taken by acquire.
func (v *verifySlots) release() { <-v.slots }

// clientAddr is the limiter's key for a request's source: the IPv4 address,
// or the /64 of an IPv6 one.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() != nil {
		return host
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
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
	addr := clientAddr(r)
	if !p.logins.take(addr, p.now()) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow/time.Second)))
		writeError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in a minute.")
		return
	}
	if !p.verifies.acquire(r.Context()) {
		return // the client went away while waiting its turn
	}
	err := p.Store.VerifyAdmin(r.Context(), req.Username, req.Password)
	p.verifies.release()
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		time.Sleep(failedLoginDelay)
		w.WriteHeader(http.StatusUnauthorized)
		return
	case err != nil:
		p.fail(w, "verify admin", err)
		return
	}
	p.logins.clear(addr)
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
