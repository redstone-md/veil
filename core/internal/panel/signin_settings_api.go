package panel

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Error codes of the sign-in settings.
const (
	errBadOIDC           = "bad_oidc"
	errOIDCDiscovery     = "oidc_discovery_failed"
	errNoAlternative     = "no_alternative_sign_in"
	errEnrollFirst       = "enroll_first"
	maxRoleMappings      = 50
	maxAllowedDomains    = 50
	defaultUsernameClaim = "preferred_username"
)

// oidcView is the identity provider as owners see and send it; the client
// secret is write-only.
type oidcView struct {
	Enabled         bool          `json:"enabled"`
	Name            string        `json:"name"`
	Issuer          string        `json:"issuer"`
	ClientID        string        `json:"client_id"`
	ClientSecret    string        `json:"client_secret,omitempty"` // in: "" keeps the stored one
	HasClientSecret bool          `json:"has_client_secret"`
	Scopes          []string      `json:"scopes"`
	UsernameClaim   string        `json:"username_claim"`
	AllowedDomains  []string      `json:"allowed_domains"`
	GroupsClaim     string        `json:"groups_claim"`
	RoleMap         []oidcRoleMap `json:"role_map"`
	AutoCreate      bool          `json:"auto_create"`
}

type signInSettingsView struct {
	Require2FA    bool     `json:"require_2fa"`
	PasswordLogin bool     `json:"password_login"`
	OIDC          oidcView `json:"oidc"`
	// ConsoleURL and RedirectURL are what to register at the provider;
	// PasskeysAvailable says whether browsers allow passkeys there.
	ConsoleURL        string `json:"console_url"`
	RedirectURL       string `json:"redirect_url"`
	PasskeysAvailable bool   `json:"passkeys_available"`
}

func (p *Panel) handleGetSignInSettings(w http.ResponseWriter, r *http.Request) {
	a, c, err := p.signInSettings(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	_, rpErr := p.relyingParty()
	view := signInSettingsView{
		Require2FA: a.Require2FA, PasswordLogin: !a.PasswordLoginOff,
		OIDC: oidcView{
			Enabled: c.Enabled, Name: c.Name, Issuer: c.Issuer, ClientID: c.ClientID,
			HasClientSecret: len(c.SecretSealed) > 0, Scopes: orEmpty(c.Scopes), UsernameClaim: c.UsernameClaim,
			AllowedDomains: orEmpty(c.AllowedDomains), GroupsClaim: c.GroupsClaim, RoleMap: orEmpty(c.RoleMap),
			AutoCreate: c.AutoCreate,
		},
		PasskeysAvailable: rpErr == nil,
	}
	// Without a console URL there is nothing to register at the provider:
	// both URLs stay empty and OIDC sign-ins do not start.
	if origin, _, err := p.consoleOrigin(); err == nil {
		view.ConsoleURL, view.RedirectURL = origin, origin+oidcCallbackPath
	}
	writeJSON(w, http.StatusOK, view)
}

// handlePutSignInSettings replaces the sign-in settings. Turning password
// sign-in off needs an owner who can sign in otherwise; requiring a second
// factor needs the caller to have one, and ends the sessions of admins who
// have none, who must then set one up. An enabled provider is discovered
// before it is saved.
func (p *Panel) handlePutSignInSettings(w http.ResponseWriter, r *http.Request) {
	var req signInSettingsView
	if !readJSON(w, r, &req) {
		return
	}
	ctx := r.Context()
	before, old, err := p.signInSettings(ctx)
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	cfg, ok := p.checkOIDC(w, r, req.OIDC, old)
	if !ok {
		return
	}
	issuer := ""
	if cfg.Enabled {
		issuer = cfg.Issuer
	}
	if !req.PasswordLogin {
		if can, err := p.Store.OwnerCanSignInWithoutPassword(ctx, issuer); err != nil || !can {
			if err != nil {
				p.fail(w, "check owner sign-in", err)
			} else {
				writeError(w, http.StatusConflict, errNoAlternative)
			}
			return
		}
	}
	if req.Require2FA && !before.Require2FA && !p.callerHasFactor(w, r) {
		return
	}
	after := before
	after.Require2FA, after.PasswordLoginOff = req.Require2FA, !req.PasswordLogin
	if after.OIDC, err = json.Marshal(cfg); err != nil {
		p.fail(w, "encode oidc settings", err)
		return
	}
	if !p.storeOK(w, "save sign-in settings", p.Store.SetAuthSettings(ctx, after)) {
		return
	}
	if after.Require2FA && !before.Require2FA && !p.endSessionsWithoutFactor(w, r) {
		return
	}
	c := changes{}
	c.add("require_2fa", before.Require2FA, after.Require2FA)
	c.add("password_login", !before.PasswordLoginOff, !after.PasswordLoginOff)
	c.add("oidc_enabled", old.Enabled, cfg.Enabled)
	c.add("oidc_name", old.Name, cfg.Name)
	c.add("oidc_issuer", old.Issuer, cfg.Issuer)
	c.add("oidc_scopes", orEmpty(old.Scopes), orEmpty(cfg.Scopes))
	c.add("oidc_username_claim", old.UsernameClaim, cfg.UsernameClaim)
	c.add("oidc_groups_claim", old.GroupsClaim, cfg.GroupsClaim)
	c.add("oidc_client_id", old.ClientID, cfg.ClientID)
	c.fieldOnly("oidc_client_secret", string(old.SecretSealed), string(cfg.SecretSealed))
	c.add("oidc_auto_create", old.AutoCreate, cfg.AutoCreate)
	c.add("oidc_role_map", orEmpty(old.RoleMap), orEmpty(cfg.RoleMap))
	c.add("oidc_allowed_domains", orEmpty(old.AllowedDomains), orEmpty(cfg.AllowedDomains))
	auditChanges(r, c)
	p.handleGetSignInSettings(w, r)
}

// checkOIDC turns the provider an owner sent into the stored form, keeping
// the stored client secret when none is sent; otherwise it has answered
// 400.
func (p *Panel) checkOIDC(w http.ResponseWriter, r *http.Request, in oidcView, old oidcConfig) (oidcConfig, bool) {
	c := oidcConfig{
		Enabled: in.Enabled, Name: strings.TrimSpace(in.Name), Issuer: strings.TrimSpace(in.Issuer),
		ClientID: strings.TrimSpace(in.ClientID), SecretSealed: old.SecretSealed, UsernameClaim: strings.TrimSpace(in.UsernameClaim),
		GroupsClaim: strings.TrimSpace(in.GroupsClaim), RoleMap: in.RoleMap, AutoCreate: in.AutoCreate,
		Scopes: []string{oidc.ScopeOpenID},
	}
	for _, s := range in.Scopes {
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(c.Scopes, s) {
			c.Scopes = append(c.Scopes, s)
		}
	}
	for _, d := range in.AllowedDomains {
		if d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@")); d != "" && !slices.Contains(c.AllowedDomains, d) {
			c.AllowedDomains = append(c.AllowedDomains, d)
		}
	}
	if c.Name == "" {
		c.Name = "SSO"
	}
	if c.UsernameClaim == "" {
		c.UsernameClaim = defaultUsernameClaim
	}
	if in.ClientSecret != "" {
		sealed, err := Seal(p.Secret, []byte(in.ClientSecret))
		if err != nil {
			p.fail(w, "seal client secret", err)
			return c, false
		}
		c.SecretSealed = sealed
	}
	ok := utf8.RuneCountInString(c.Name) <= 64 && len(c.RoleMap) <= maxRoleMappings && len(c.AllowedDomains) <= maxAllowedDomains
	for _, m := range c.RoleMap {
		ok = ok && m.Group != "" && (m.Workspace == "" && m.Role.Valid() || m.Workspace != "" && m.Role.ValidInWorkspace())
	}
	if c.Enabled {
		ok = ok && issuerAllowed(c.Issuer) && c.ClientID != ""
	}
	if !ok {
		writeError(w, http.StatusBadRequest, errBadOIDC)
		return c, false
	}
	if c.Enabled {
		if _, err := p.discoverOIDC(r.Context(), c); err != nil {
			p.logger().Warn("OIDC discovery failed", "issuer", c.Issuer, "err", err)
			writeError(w, http.StatusBadRequest, errOIDCDiscovery)
			return c, false
		}
	}
	return c, true
}

// callerHasFactor reports whether the caller has a second factor; otherwise
// it has answered 409 enroll_first, so an owner cannot require what they
// would be locked out by.
func (p *Panel) callerHasFactor(w http.ResponseWriter, r *http.Request) bool {
	f, err := p.Store.SecondFactorsOf(r.Context(), principalFrom(r.Context()).Admin)
	switch {
	case err != nil:
		p.fail(w, "read second factors", err)
		return false
	case !f.Any():
		writeError(w, http.StatusConflict, errEnrollFirst)
		return false
	}
	return true
}

// endSessionsWithoutFactor signs out every admin without a second factor:
// their next password sign-in opens an enrollment session.
func (p *Panel) endSessionsWithoutFactor(w http.ResponseWriter, r *http.Request) bool {
	ctx := r.Context()
	admins, err := p.Store.ListAdmins(ctx)
	if err != nil {
		p.fail(w, "list admins", err)
		return false
	}
	factors, err := p.Store.SecondFactors(ctx)
	if err != nil {
		p.fail(w, "list second factors", err)
		return false
	}
	for _, a := range admins {
		if !factors[a.Username].Any() && !p.storeOK(w, "revoke sessions", p.Store.RevokeSessions(ctx, a.Username, "")) {
			return false
		}
	}
	return true
}

// handleSignInMethods is GET /api/auth/methods: what the sign-in page
// offers. It is public and says nothing about any admin.
func (p *Panel) handleSignInMethods(w http.ResponseWriter, r *http.Request) {
	a, c, err := p.signInSettings(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	_, rpErr := p.relyingParty()
	out := map[string]any{"password": !a.PasswordLoginOff, "passkey": rpErr == nil, "oidc": nil}
	if c.Enabled {
		out["oidc"] = map[string]string{"name": c.Name}
	}
	writeJSON(w, http.StatusOK, out)
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
