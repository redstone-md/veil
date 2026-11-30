// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// --- response headers --------------------------------------------------

// contentSecurityPolicy pins the page to its own origin. Inline scripts
// are allowed only by hash (computed from the embedded page at start-up),
// so injected markup cannot run code even if an XSS slipped in.
var contentSecurityPolicy = func() string {
	var hashes []string
	re := regexp.MustCompile(`(?s)<script(?:\s[^>]*)?>(.*?)</script>`)
	for _, m := range re.FindAllSubmatch(indexHTML, -1) {
		sum := sha256.Sum256(m[1])
		hashes = append(hashes, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'")
	}
	return "default-src 'none'; script-src " + strings.Join(hashes, " ") +
		"; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'" +
		"; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}()

func securityHeaders(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("Content-Security-Policy", contentSecurityPolicy)
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Cross-Origin-Opener-Policy", "same-origin")
		hd.Set("Cross-Origin-Resource-Policy", "same-origin")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			// Responses can carry freshly generated private keys.
			hd.Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// --- Host check (DNS rebinding) ------------------------------------------

// hostAllowed accepts IP literals, "localhost" and explicitly allowed
// names. A DNS-rebinding page reaches the admin port under its own
// domain name, which is rejected here.
func hostAllowed(r *http.Request, allowed map[string]bool) bool {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(strings.ToLower(host), "[]")
	if host == "localhost" || net.ParseIP(host) != nil {
		return true
	}
	return allowed[host]
}

// --- sessions -------------------------------------------------------------

const sessionTTL = 12 * time.Hour

type sessionStore struct {
	mu sync.Mutex
	m  map[string]sessionEntry
}

type sessionEntry struct {
	user    string
	expires time.Time
}

func (s *sessionStore) issue(user string) string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]sessionEntry{}
	}
	now := time.Now()
	for k, e := range s.m { // opportunistic GC
		if now.After(e.expires) {
			delete(s.m, k)
		}
	}
	s.m[tok] = sessionEntry{user: user, expires: now.Add(sessionTTL)}
	return tok
}

func (s *sessionStore) valid(tok string) bool {
	if len(tok) != 64 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.m {
		if subtle.ConstantTimeCompare([]byte(k), []byte(tok)) == 1 {
			return time.Now().Before(e.expires)
		}
	}
	return false
}

func (s *sessionStore) revoke(tok string) {
	s.mu.Lock()
	delete(s.m, tok)
	s.mu.Unlock()
}

// --- brute-force limiter -----------------------------------------------------

// loginLimiter throttles password checks: a client IP that keeps
// failing is locked out with exponential backoff, and at most
// maxConcurrentChecks bcrypt comparisons run at once, so a flood of
// guesses can neither brute-force a password nor burn every CPU.
type loginLimiter struct {
	mu    sync.Mutex
	fails map[string]*failRecord
	sem   chan struct{}
}

type failRecord struct {
	n     int
	until time.Time
	last  time.Time
}

const maxConcurrentChecks = 4

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{fails: map[string]*failRecord{}, sem: make(chan struct{}, maxConcurrentChecks)}
}

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// allow reports whether ip may attempt a login now.
func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	f := l.fails[ip]
	return f == nil || time.Now().After(f.until)
}

func (l *loginLimiter) failed(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if len(l.fails) > 10000 { // bound memory under a distributed flood
		for k, f := range l.fails {
			if now.Sub(f.last) > time.Hour {
				delete(l.fails, k)
			}
		}
	}
	f := l.fails[ip]
	if f == nil || now.Sub(f.last) > time.Hour {
		f = &failRecord{}
		l.fails[ip] = f
	}
	f.n++
	f.last = now
	if f.n >= 5 {
		d := time.Second << min(f.n-5, 10) // 1 s … ~17 min
		f.until = now.Add(d)
	}
}

func (l *loginLimiter) succeeded(ip string) {
	l.mu.Lock()
	delete(l.fails, ip)
	l.mu.Unlock()
}
