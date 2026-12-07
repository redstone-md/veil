package panel

import (
	"container/list"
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

// Sign-in limits. Each address may try loginAttemptsPerIP times per
// loginWindow: an IPv4 address on its own, an IPv6 address as its /64 and,
// more loosely, as its /48. Failures from everywhere together are paced at
// loginFailRate a second after a burst of loginFailBurst.
const (
	loginWindow        = time.Minute
	loginAttemptsPerIP = 5
	loginAttemptsPer48 = 20
	loginFailRate      = 2
	loginFailBurst     = 20
	maxLoginWait       = 3 * time.Second // longest an attempt waits its turn
	maxLoginAddrs      = 10_000          // address buckets held at most
	loginPrunePerCall  = 16              // expired buckets dropped per attempt, at most
)

// addrKey is one bucket an attempt counts against, with its limit.
type addrKey struct {
	key   string
	limit int
}

// addrKeys returns the buckets an attempt from ip counts against: the IPv4
// address, or the /64 and the /48 of an IPv6 one.
func addrKeys(ip string) []addrKey {
	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.To4() != nil {
		return []addrKey{{ip, loginAttemptsPerIP}}
	}
	return []addrKey{
		{parsed.Mask(net.CIDRMask(64, 128)).String() + "/64", loginAttemptsPerIP},
		{parsed.Mask(net.CIDRMask(48, 128)).String() + "/48", loginAttemptsPer48},
	}
}

// loginBucket is one key's attempts within the window, oldest first.
type loginBucket struct {
	key      string
	attempts []time.Time
}

// loginLimiter counts sign-in attempts per address bucket. An attempt with
// any of its buckets full is refused before the password is checked; a
// successful sign-in clears its buckets. Guessing from everywhere together
// is paced by failurePace, which refuses only when the wait would pass its
// bound, and verifySlots bounds the CPU.
//
// Buckets sit in a list ordered by last attempt, so expired ones are pruned
// from the front a few per call, and past maxLoginAddrs the least recently
// used is evicted. The zero value is ready to use.
type loginLimiter struct {
	mu    sync.Mutex
	byKey map[string]*list.Element // of *loginBucket
	lru   list.List                // least recently used at the front
}

// take records an attempt at now against keys, or reports false when one of
// them is full.
func (l *loginLimiter) take(keys []addrKey, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byKey == nil {
		l.byKey = make(map[string]*list.Element)
	}
	cutoff := now.Add(-loginWindow)
	for range loginPrunePerCall {
		front := l.lru.Front()
		if front == nil {
			break
		}
		if b := front.Value.(*loginBucket); len(b.attempts) > 0 && b.attempts[len(b.attempts)-1].After(cutoff) {
			break
		}
		l.remove(front)
	}
	for _, k := range keys {
		e, ok := l.byKey[k.key]
		if !ok {
			continue
		}
		b := e.Value.(*loginBucket)
		if b.attempts = since(b.attempts, cutoff); len(b.attempts) == 0 {
			l.remove(e) // never keep an empty bucket
		} else if len(b.attempts) >= k.limit {
			return false
		}
	}
	for _, k := range keys {
		e, ok := l.byKey[k.key]
		if !ok {
			if l.lru.Len() >= maxLoginAddrs {
				l.remove(l.lru.Front())
			}
			e = l.lru.PushBack(&loginBucket{key: k.key})
			l.byKey[k.key] = e
		}
		b := e.Value.(*loginBucket)
		b.attempts = append(b.attempts, now)
		l.lru.MoveToBack(e)
	}
	return true
}

func (l *loginLimiter) remove(e *list.Element) {
	delete(l.byKey, e.Value.(*loginBucket).key)
	l.lru.Remove(e)
}

// clear forgets the attempts in keys after a successful sign-in.
func (l *loginLimiter) clear(keys []addrKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		if e, ok := l.byKey[k.key]; ok {
			l.remove(e)
		}
	}
}

// since drops the times at or before cutoff from ts, which is in order.
func since(ts []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(ts) && !ts[i].After(cutoff) {
		i++
	}
	return ts[i:]
}

// failurePace is a token bucket over every sign-in attempt: loginFailBurst
// tokens, refilled at loginFailRate a second. An attempt takes a token before
// its password check and a success gives it back, so only failures use the
// bucket up. Once it is empty an attempt waits for its token, up to
// maxLoginWait; one that would wait longer is refused without taking a
// token, so a flood never builds a queue that later sign-ins wait behind. A
// guesser on any number of addresses gets about loginFailRate guesses a
// second. The zero value is ready to use.
type failurePace struct {
	mu      sync.Mutex
	started bool
	tokens  float64
	last    time.Time
}

// reserve takes a token at now and returns how long to wait before using
// it, or ok false, taking nothing, when that wait would pass maxLoginWait.
func (p *failurePace) reserve(now time.Time) (wait time.Duration, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started {
		p.started, p.tokens, p.last = true, loginFailBurst, now
	}
	if now.After(p.last) {
		p.tokens = min(loginFailBurst, p.tokens+now.Sub(p.last).Seconds()*loginFailRate)
		p.last = now
	}
	wait = time.Duration(max(0, 1-p.tokens) * float64(time.Second) / loginFailRate)
	if wait > maxLoginWait {
		return 0, false
	}
	p.tokens--
	return wait, true
}

// refund gives back a token reserve took: the sign-in succeeded, or its
// client stopped waiting.
func (p *failurePace) refund() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tokens = min(loginFailBurst, p.tokens+1)
}

// sleepCtx sleeps for d, or reports false when ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
		return false
	}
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

// refuseLogin answers a sign-in over a limit, before any password check.
func refuseLogin(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow/time.Second)))
	writeError(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in a minute.")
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
	if !sleepCtx(ctx, turn) || !p.verifies.acquire(ctx) {
		p.pace.refund()
		return
	}
	err := p.Store.VerifyAdmin(ctx, req.Username, req.Password)
	p.verifies.release()
	switch {
	case errors.Is(err, store.ErrBadCredentials):
		time.Sleep(failedLoginDelay)
		w.WriteHeader(http.StatusUnauthorized)
		return
	case err != nil:
		// Not a guess, so it spends nothing of the pace.
		p.pace.refund()
		p.fail(w, "verify admin", err)
		return
	}
	p.pace.refund()
	p.logins.clear(keys)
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
