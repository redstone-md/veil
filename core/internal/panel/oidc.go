package panel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/redstone-md/veil/core/internal/panel/authz"
	"github.com/redstone-md/veil/core/internal/panel/store"
)

// oidcRoleMap gives the admins whose groups claim holds Group a role:
// across the panel, or in Workspace.
type oidcRoleMap struct {
	Group     string     `json:"group"`
	Role      authz.Role `json:"role"`
	Workspace string     `json:"workspace,omitempty"`
}

// oidcConfig is the identity provider an owner set up in Settings, as the
// store keeps it (store.AuthSettings.OIDC). The client secret is sealed
// with the panel secret.
type oidcConfig struct {
	Enabled        bool          `json:"enabled"`
	Name           string        `json:"name"`
	Issuer         string        `json:"issuer"`
	ClientID       string        `json:"client_id"`
	SecretSealed   []byte        `json:"client_secret_sealed,omitempty"`
	Scopes         []string      `json:"scopes"`
	UsernameClaim  string        `json:"username_claim"`
	AllowedDomains []string      `json:"allowed_domains"`
	GroupsClaim    string        `json:"groups_claim"`
	RoleMap        []oidcRoleMap `json:"role_map"`
	AutoCreate     bool          `json:"auto_create"`
}

// signInSettings reads the sign-in settings and the identity provider.
func (p *Panel) signInSettings(ctx context.Context) (store.AuthSettings, oidcConfig, error) {
	a, err := p.Store.GetAuthSettings(ctx)
	if err != nil {
		return a, oidcConfig{}, err
	}
	var c oidcConfig
	if len(a.OIDC) > 0 {
		if err := json.Unmarshal(a.OIDC, &c); err != nil {
			return a, oidcConfig{}, err
		}
	}
	return a, c, nil
}

// passwordlessGuard is what changes to sign-in methods must keep now: an
// owner who can sign in, while password sign-in is off.
func (p *Panel) passwordlessGuard(ctx context.Context) (store.PasswordlessGuard, error) {
	a, c, err := p.signInSettings(ctx)
	if err != nil {
		return store.PasswordlessGuard{}, err
	}
	g := store.PasswordlessGuard{Active: a.PasswordLoginOff}
	if c.Enabled {
		g.Issuer = c.Issuer
	}
	return g, nil
}

// oidcTimeout bounds each call to the identity provider.
const oidcTimeout = 10 * time.Second

var oidcHTTP = &http.Client{Timeout: oidcTimeout}

// oidcClient is a configured provider: its discovered endpoints, the
// OAuth 2 client and the ID token verifier.
type oidcClient struct {
	key      string
	cfg      oidcConfig
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// oidcCache keeps the client of the current configuration, so discovery
// runs once per configuration and process rather than per sign-in. The
// lock guards the client only: discovery runs outside it, so a slow
// provider holds back only the requests waiting for it, each until its
// own deadline. Sign-ins that miss a cold cache together each discover.
type oidcCache struct {
	mu     sync.Mutex
	client *oidcClient
}

// get returns the cached client of configuration key, or nil.
func (c *oidcCache) get(key string) *oidcClient {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil && c.client.key == key {
		return c.client
	}
	return nil
}

// put caches client.
func (c *oidcCache) put(client *oidcClient) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.client = client
}

// errOIDCOff: no identity provider is enabled.
var errOIDCOff = errors.New("panel: OIDC sign-in is off")

// oidcClient returns the client for the enabled provider, running
// discovery when the configuration changed since the last call.
func (p *Panel) oidcClient(ctx context.Context) (*oidcClient, error) {
	_, cfg, err := p.signInSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, errOIDCOff
	}
	// The provider sends the browser back to the console, so there is no
	// sign-in without a console URL.
	origin, _, err := p.consoleOrigin()
	if err != nil {
		return nil, err
	}
	redirect := origin + oidcCallbackPath
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("encode oidc settings: %w", err)
	}
	sum := sha256.Sum256(append(raw, redirect...))
	key := hex.EncodeToString(sum[:])
	if c := p.oidc.get(key); c != nil {
		return c, nil
	}
	c, err := p.discoverOIDC(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c.key, c.oauth.RedirectURL = key, redirect
	p.oidc.put(c)
	return c, nil
}

// discoverOIDC reads the provider's discovery document and builds its
// client, without the redirect URL.
func (p *Panel) discoverOIDC(ctx context.Context, cfg oidcConfig) (*oidcClient, error) {
	secret, err := Unseal(p.Secret, cfg.SecretSealed)
	if len(cfg.SecretSealed) == 0 {
		secret, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(oidc.ClientContext(ctx, oidcHTTP), oidcTimeout)
	defer cancel()
	provider, err := oidc.NewProvider(ctx, cfg.Issuer)
	if err != nil {
		return nil, err
	}
	return &oidcClient{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID: cfg.ClientID, ClientSecret: string(secret), Endpoint: provider.Endpoint(),
			Scopes: cfg.Scopes,
		},
		verifier: provider.VerifierContext(oidc.ClientContext(context.Background(), oidcHTTP),
			&oidc.Config{ClientID: cfg.ClientID}),
	}, nil
}

// issuerAllowed reports whether issuer may be used: https://, or http://
// to this host for a provider on the same machine.
func issuerAllowed(issuer string) bool {
	u, err := url.Parse(issuer)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && (u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback()))
}

// oidcClaims is what the panel reads from an ID token.
type oidcClaims struct {
	Subject  string
	Username string
	Email    string
	Verified *bool
	Groups   []string
}

// readClaims picks the configured claims out of the token's claims.
func readClaims(cfg oidcConfig, sub string, all map[string]any) oidcClaims {
	c := oidcClaims{Subject: sub}
	c.Email, _ = all["email"].(string)
	if v, ok := all["email_verified"].(bool); ok {
		c.Verified = &v
	}
	c.Username, _ = all[cfg.UsernameClaim].(string)
	switch g := all[cfg.GroupsClaim].(type) {
	case string:
		c.Groups = []string{g}
	case []any:
		for _, v := range g {
			if s, ok := v.(string); ok {
				c.Groups = append(c.Groups, s)
			}
		}
	}
	return c
}

// domainAllowed reports whether the email may sign in: any, when no
// domains are listed; else a listed domain whose address the provider
// says is verified. A token without email_verified is refused, since
// anyone may claim an address at a provider that does not check it.
func domainAllowed(cfg oidcConfig, c oidcClaims) bool {
	if len(cfg.AllowedDomains) == 0 {
		return true
	}
	at := strings.LastIndexByte(c.Email, '@')
	if at < 0 || c.Verified == nil || !*c.Verified {
		return false
	}
	domain := strings.ToLower(c.Email[at+1:])
	for _, d := range cfg.AllowedDomains {
		if domain == d {
			return true
		}
	}
	return false
}

// mappedAccess is the role the groups claim maps to: the first panel-wide
// role that matches, else the first matching role in each workspace,
// sorted by workspace.
// mapped is false when role mapping is configured and nothing matched;
// with no mapping configured it is true and the result empty.
func mappedAccess(cfg oidcConfig, groups []string) (role authz.Role, grants []store.WorkspaceGrant, mapped bool) {
	if cfg.GroupsClaim == "" || len(cfg.RoleMap) == 0 {
		return "", nil, true
	}
	in := map[string]bool{}
	for _, g := range groups {
		in[g] = true
	}
	seen := map[string]bool{}
	for _, m := range cfg.RoleMap {
		switch {
		case !in[m.Group]:
		case m.Workspace == "":
			return m.Role, nil, true
		case !seen[m.Workspace]:
			seen[m.Workspace] = true
			grants = append(grants, store.WorkspaceGrant{Workspace: m.Workspace, Role: m.Role})
		}
	}
	// In workspace order, as the store lists an admin's grants, so an
	// unchanged mapping compares equal to what is stored.
	slices.SortFunc(grants, func(a, b store.WorkspaceGrant) int { return strings.Compare(a.Workspace, b.Workspace) })
	return "", grants, len(grants) > 0
}
