// Package admin implements the embedded HTTP admin endpoint for a
// Veil server: a small REST surface over the user store, plus a
// minimal HTML dashboard. Authentication is HTTP Basic backed by
// the admin_users table in the same SQLite database.
//
// The admin server SHOULD be bound to 127.0.0.1 in production and
// reached via SSH local-forwarding. Binding to a public interface
// emits a loud warning at startup; nothing else stops you, but the
// log says it.
package admin

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/buildinfo"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/sharelink"
	"github.com/redstone-md/veil/core/internal/users"
)

//go:embed assets/index.html
var indexHTML []byte

// Server is the embedded admin HTTP service.
type Server struct {
	store        *users.Store
	logger       *slog.Logger
	addr         string
	srv          *http.Server
	serverInfo   *ServerInfo
	sessions     sessionStore
	limiter      *loginLimiter
	allowedHosts map[string]bool
}

// Config parameterises a Server.
type Config struct {
	// Addr is the host:port to bind. Recommended: "127.0.0.1:8443".
	Addr string

	// Store is the opened user database that the API operates on.
	Store *users.Store

	// Logger receives operational events.
	Logger *slog.Logger

	// ServerInfo, when set, surfaces the running server's static
	// pubkey and transport list through /api/server-info so that
	// installer / GUI consumers can compose share-links without
	// asking the operator to type or copy these values by hand.
	ServerInfo *ServerInfo

	// AllowedHosts are extra Host-header names (besides IP literals
	// and localhost) the admin UI may be reached under, e.g. a name
	// used through a reverse proxy. Everything else is rejected as a
	// possible DNS-rebinding attempt.
	AllowedHosts []string
}

// ServerInfo describes a running Veil server enough for clients to
// build a working veil:// share-link without operator copy-paste.
type ServerInfo struct {
	StaticPubkeyB64 string          `json:"static_pubkey_b64"`
	Transports      []TransportInfo `json:"transports"`
}

// TransportInfo is one wire-level adapter the server exposes.
type TransportInfo struct {
	Type string `json:"type"`           // "reality" / "wss" / "quic" / "masque"
	Addr string `json:"addr"`           // host:port the operator binds
	SNI  string `json:"sni,omitempty"`  // for reality / wss
	Path string `json:"path,omitempty"` // for wss / masque
}

// New constructs the admin server.
func New(cfg Config) (*Server, error) {
	if cfg.Store == nil {
		return nil, errors.New("admin: store is required")
	}
	if cfg.Addr == "" {
		cfg.Addr = "127.0.0.1:8443"
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	host, _, _ := net.SplitHostPort(cfg.Addr)
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		// Plain HTTP: credentials and freshly generated private keys
		// would cross the network unencrypted.
		cfg.Logger.Warn("admin endpoint bound to a non-loopback address over plain HTTP",
			"addr", cfg.Addr,
			"hint", "bind to 127.0.0.1 and reach it through an SSH local forward")
	}

	s := &Server{
		store:        cfg.Store,
		logger:       cfg.Logger,
		addr:         cfg.Addr,
		serverInfo:   cfg.ServerInfo,
		limiter:      newLoginLimiter(),
		allowedHosts: map[string]bool{},
	}
	for _, h := range cfg.AllowedHosts {
		s.allowedHosts[strings.ToLower(h)] = true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/dashboard", s.requireAuth(s.handleDashboard))
	mux.HandleFunc("/api/users", s.requireAuth(s.handleUsers))
	mux.HandleFunc("/api/users/", s.requireAuth(s.handleUserOne))
	mux.HandleFunc("/api/version", s.handleVersion)
	mux.HandleFunc("/api/server-info", s.requireAuth(s.handleServerInfo))
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/logout", s.requireAuth(s.handleLogout))
	s.srv = &http.Server{
		Addr:              cfg.Addr,
		Handler:           securityHeaders(s.guard(mux)),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	return s, nil
}

// Run blocks serving requests until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shutdownCtx)
	}()
	s.logger.Info("admin listening", "addr", s.addr)
	if err := s.srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("admin: serve: %w", err)
	}
	return nil
}

// guard rejects requests that arrive under a foreign Host name (DNS
// rebinding) and, for the API, requests without the X-Veil-Admin
// header: browsers only send custom headers on same-origin requests
// (there is no CORS), so this stops cross-site request forgery even
// when the browser holds credentials.
func (s *Server) guard(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r, s.allowedHosts) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/version" {
			if r.Header.Get("X-Veil-Admin") != "1" {
				http.Error(w, "missing X-Veil-Admin header", http.StatusForbidden)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodDelete &&
				!strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "content-type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		}
		h.ServeHTTP(w, r)
	})
}

// requireAuth accepts a session token (Authorization: Bearer, from
// /api/login) or HTTP Basic credentials (scripts / curl). Password
// checks go through the brute-force limiter.
func (s *Server) requireAuth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			if s.sessions.valid(tok) {
				h(w, r)
				return
			}
			s.respondAuth(w)
			return
		}
		if _, ok := s.checkPassword(w, r); ok {
			h(w, r)
		}
	}
}

// checkPassword verifies HTTP Basic credentials under the limiter and
// writes the error response itself on failure.
func (s *Server) checkPassword(w http.ResponseWriter, r *http.Request) (string, bool) {
	user, pass, ok := r.BasicAuth()
	if !ok {
		s.respondAuth(w)
		return "", false
	}
	ip := clientIP(r)
	if !s.limiter.allow(ip) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "too many failed logins; try again later", http.StatusTooManyRequests)
		return "", false
	}
	select {
	case s.limiter.sem <- struct{}{}:
	case <-r.Context().Done():
		return "", false
	}
	err := s.store.VerifyAdminPassword(r.Context(), user, pass)
	<-s.limiter.sem
	if err != nil {
		s.limiter.failed(ip)
		s.logger.Warn("admin login failed", "remote", ip)
		s.respondAuth(w)
		return "", false
	}
	s.limiter.succeeded(ip)
	return user, true
}

// handleLogin exchanges Basic credentials for a session token, so the
// web UI never keeps the password.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	user, ok := s.checkPassword(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      s.sessions.issue(user),
		"expires_in": int(sessionTTL.Seconds()),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		s.sessions.revoke(tok)
	}
	w.WriteHeader(http.StatusNoContent)
}

// respondAuth answers 401 without a WWW-Authenticate challenge: the
// browser must never cache Basic credentials for this origin (that is
// what made cross-site requests carry them).
func (s *Server) respondAuth(w http.ResponseWriter) {
	http.Error(w, "Unauthorized", http.StatusUnauthorized)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

// handleServerInfo returns the server-side information installer /
// GUI clients need to assemble a working share-link without forcing
// the operator to copy any base64 by hand. Empty (or near-empty)
// when admin runs without --server-config.
func (s *Server) handleServerInfo(w http.ResponseWriter, _ *http.Request) {
	if s.serverInfo == nil {
		writeJSON(w, http.StatusOK, ServerInfo{})
		return
	}
	writeJSON(w, http.StatusOK, *s.serverInfo)
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version": buildinfo.Version,
		"commit":  buildinfo.Commit,
		"date":    buildinfo.Date,
	})
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	all, err := s.store.ListUsers(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	stats := struct {
		Users     int   `json:"users_total"`
		Active    int   `json:"users_active"`
		BytesUsed int64 `json:"bytes_used_current_month"`
		Quotas    int   `json:"users_with_quota"`
		QuotaUsed int   `json:"users_at_quota"`
	}{}
	for _, u := range all {
		stats.Users++
		if u.Status == users.StatusActive {
			stats.Active++
		}
		stats.BytesUsed += u.UsedBytesCurrentMonth
		if u.QuotaBytesPerMonth != nil {
			stats.Quotas++
			if u.UsedBytesCurrentMonth >= *u.QuotaBytesPerMonth {
				stats.QuotaUsed++
			}
		}
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		all, err := s.store.ListUsers(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, mapUsers(all))
	case http.MethodPost:
		var body struct {
			Name      string `json:"name"`
			PubkeyB64 string `json:"pubkey_b64"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json: "+err.Error(), http.StatusBadRequest)
			return
		}
		if body.Name == "" || len(body.Name) > 128 {
			http.Error(w, "name is required (max 128 chars)", http.StatusBadRequest)
			return
		}
		if body.PubkeyB64 != "" && !validPubkey(body.PubkeyB64) {
			http.Error(w, "pubkey_b64 must be a base64 X25519 public key (32 bytes)", http.StatusBadRequest)
			return
		}
		// When the caller does not bring its own keypair, generate
		// one server-side and return the private half once in the
		// response. Mirrors the CLI's `veil user add` (without
		// --pubkey) so the GUI / installer can ship a one-shot
		// share-link without forcing the operator to pre-generate
		// keys on the client.
		var generatedPriv []byte
		if body.PubkeyB64 == "" {
			kp, gerr := crypto.GenerateKeypair()
			if gerr != nil {
				http.Error(w, "key generation failed: "+gerr.Error(), http.StatusInternalServerError)
				return
			}
			body.PubkeyB64 = base64.StdEncoding.EncodeToString(kp.Public)
			generatedPriv = kp.Private
		}
		u, err := s.store.CreateUser(r.Context(), body.Name, body.PubkeyB64)
		if err != nil {
			if errors.Is(err, users.ErrDuplicateName) || errors.Is(err, users.ErrDuplicateKey) {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		view := mapUser(u)
		if generatedPriv != nil {
			// One-shot return; the server keeps no copy. This is
			// surfaced to the operator inside the admin GUI / API
			// response only — never logged or persisted.
			view.PrivkeyB64 = base64.StdEncoding.EncodeToString(generatedPriv)
			view.Link = s.userLink(view.PrivkeyB64)
		}
		writeJSON(w, http.StatusCreated, view)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleUserOne(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/users/")
	parts := strings.Split(rest, "/")
	id := parts[0]
	if id == "" {
		http.NotFound(w, r)
		return
	}
	switch {
	case len(parts) == 1 && r.Method == http.MethodGet:
		u, err := s.store.GetUser(r.Context(), id)
		if err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, mapUser(u))
	case len(parts) == 1 && r.Method == http.MethodPatch:
		s.handleUserPatch(w, r, id)
	case len(parts) == 1 && r.Method == http.MethodDelete:
		if err := s.store.DeleteUser(r.Context(), id); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case len(parts) == 2 && parts[1] == "regen" && r.Method == http.MethodPost:
		var body struct {
			PubkeyB64 string `json:"pubkey_b64"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		// Empty pubkey: rotate to a server-generated keypair and return
		// the private half (and a link) once, as on creation. The old
		// key — and every link that carried it — stops working.
		var priv string
		if body.PubkeyB64 == "" {
			kp, gerr := crypto.GenerateKeypair()
			if gerr != nil {
				http.Error(w, "key generation failed", http.StatusInternalServerError)
				return
			}
			body.PubkeyB64 = base64.StdEncoding.EncodeToString(kp.Public)
			priv = base64.StdEncoding.EncodeToString(kp.Private)
		}
		if !validPubkey(body.PubkeyB64) {
			http.Error(w, "pubkey_b64 must be a base64 X25519 public key (32 bytes)", http.StatusBadRequest)
			return
		}
		if err := s.store.RegenKey(r.Context(), id, body.PubkeyB64); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
		if priv == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"pubkey_b64":  body.PubkeyB64,
			"privkey_b64": priv,
			"link":        s.userLink(priv),
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleUserPatch(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Status             *string `json:"status,omitempty"`
		QuotaBytesPerMonth *int64  `json:"quota_bytes_per_month,omitempty"`
		ClearQuota         bool    `json:"clear_quota,omitempty"`
		ExpiresAtUnix      *int64  `json:"expires_at,omitempty"`
		ClearExpiry        bool    `json:"clear_expiry,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if body.Status != nil {
		switch users.Status(*body.Status) {
		case users.StatusActive, users.StatusRevoked, users.StatusExpired, users.StatusQuotaExceeded:
		default:
			http.Error(w, "unknown status", http.StatusBadRequest)
			return
		}
		if err := s.store.SetStatus(r.Context(), id, users.Status(*body.Status)); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
	}
	if body.ClearQuota {
		if err := s.store.SetQuota(r.Context(), id, nil); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
	} else if body.QuotaBytesPerMonth != nil {
		if *body.QuotaBytesPerMonth < 0 {
			http.Error(w, "quota must be >= 0 (0 = unlimited)", http.StatusBadRequest)
			return
		}
		if err := s.store.SetQuota(r.Context(), id, body.QuotaBytesPerMonth); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
	}
	if body.ClearExpiry {
		if err := s.store.SetExpiry(r.Context(), id, nil); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
	} else if body.ExpiresAtUnix != nil {
		t := time.Unix(*body.ExpiresAtUnix, 0)
		if err := s.store.SetExpiry(r.Context(), id, &t); err != nil {
			s.respondNotFoundOrErr(w, err)
			return
		}
	}
	u, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		s.respondNotFoundOrErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, mapUser(u))
}

func (s *Server) respondNotFoundOrErr(w http.ResponseWriter, err error) {
	if errors.Is(err, users.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// userView is the JSON-marshalable representation of a user.
//
// PrivkeyB64 is populated only on the response from a server-generated
// keypair (POST /api/users with empty pubkey_b64) — the server keeps
// no copy after that single response. All other endpoints leave it
// blank.
type userView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PubkeyB64  string `json:"pubkey_b64"`
	PrivkeyB64 string `json:"privkey_b64,omitempty"`
	// Link is a ready veil:// link (sharelink format) carrying the
	// generated private key; returned together with PrivkeyB64 when
	// the server knows its public key and transports.
	Link                  string `json:"link,omitempty"`
	CreatedAt             int64  `json:"created_at"`
	ExpiresAt             *int64 `json:"expires_at,omitempty"`
	QuotaBytesPerMonth    *int64 `json:"quota_bytes_per_month,omitempty"`
	UsedBytesCurrentMonth int64  `json:"used_bytes_current_month"`
	LastSeen              *int64 `json:"last_seen,omitempty"`
	Status                string `json:"status"`
}

func mapUser(u *users.User) userView {
	v := userView{
		ID:                    u.ID,
		Name:                  u.Name,
		PubkeyB64:             u.PubkeyB64,
		CreatedAt:             u.CreatedAt.Unix(),
		Status:                string(u.Status),
		UsedBytesCurrentMonth: u.UsedBytesCurrentMonth,
	}
	if u.ExpiresAt != nil {
		ts := u.ExpiresAt.Unix()
		v.ExpiresAt = &ts
	}
	if u.QuotaBytesPerMonth != nil {
		q := *u.QuotaBytesPerMonth
		v.QuotaBytesPerMonth = &q
	}
	if u.LastSeen != nil {
		ts := u.LastSeen.Unix()
		v.LastSeen = &ts
	}
	return v
}

func mapUsers(in []*users.User) []userView {
	out := make([]userView, 0, len(in))
	for _, u := range in {
		out = append(out, mapUser(u))
	}
	return out
}

// _ keeps strconv referenced even if removed from later code paths.
var _ = strconv.Itoa

func validPubkey(b64 string) bool {
	raw, err := base64.StdEncoding.DecodeString(b64)
	return err == nil && len(raw) == 32
}

// userLink builds the veil:// link for a client private key, listing
// every transport the server exposes. Empty when server info is not
// configured (admin started without --server-config).
func (s *Server) userLink(privB64 string) string {
	si := s.serverInfo
	if si == nil || si.StaticPubkeyB64 == "" || len(si.Transports) == 0 {
		return ""
	}
	cfg := config.ClientConfig{
		ServerStaticKeyB64: si.StaticPubkeyB64,
		StaticKeyInlineB64: privB64,
	}
	for _, t := range si.Transports {
		cs := config.ClientServer{
			Type: config.TransportType(t.Type),
			Addr: t.Addr,
			SNI:  t.SNI,
			Path: t.Path,
		}
		if cs.Type == config.TransportReality {
			cs.Fingerprint = "rotate"
		}
		cfg.Servers = append(cfg.Servers, cs)
	}
	link, err := sharelink.Encode(&cfg)
	if err != nil {
		return ""
	}
	return link
}
