package panel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/redstone-md/veil/core/internal/panel/store"
)

// An OIDC sign-in waits for the provider as a challenge; its token rides
// in a cookie that only the callback path receives. The cookie is
// SameSite=Lax: the provider's redirect is a cross-site navigation, which
// a Strict cookie would not come back with.
const (
	oidcKind   = "oidc"
	oidcCookie = "veil_oidc"
	oidcPath   = "/api/auth/oidc/"
	oidcTTL    = 10 * time.Minute

	errOIDCUnavailable = "oidc_unavailable"
	errNoOwnerSignIn   = "no_owner_sign_in"
)

// oidcStep is what the callback needs from the start of a sign-in or a
// link: the state and nonce it must see again and the PKCE verifier.
type oidcStep struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Link     bool   `json:"link,omitempty"`
}

// randomToken is 256 random bits, URL-safe.
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// handleOIDCStart is POST /api/auth/oidc/start: the provider's sign-in
// URL to send the browser to.
func (p *Panel) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if p.limitStart(w, r) {
		p.startOIDC(w, r, "")
	}
}

// handleOIDCLink is POST /api/me/oidc/link: as a sign-in, but the callback
// links the provider account to the caller.
func (p *Panel) handleOIDCLink(w http.ResponseWriter, r *http.Request) {
	if p.recent(w, r) {
		p.startOIDC(w, r, principalFrom(r.Context()).Admin)
	}
}

func (p *Panel) startOIDC(w http.ResponseWriter, r *http.Request, linkTo string) {
	client, err := p.oidcClient(r.Context())
	if err != nil {
		if !errors.Is(err, errOIDCOff) {
			p.logger().Warn("OIDC provider unavailable", "err", err)
		}
		writeError(w, http.StatusConflict, errOIDCUnavailable)
		return
	}
	step := oidcStep{Verifier: oauth2.GenerateVerifier(), Link: linkTo != ""}
	if step.State, err = randomToken(); err == nil {
		step.Nonce, err = randomToken()
	}
	if err != nil {
		p.fail(w, "generate oidc state", err)
		return
	}
	data, _ := json.Marshal(step)
	now := p.now()
	token, err := p.Store.NewChallenge(r.Context(), store.Challenge{Kind: oidcKind, Admin: linkTo, Data: data}, now, now.Add(oidcTTL))
	if err != nil {
		p.fail(w, "start oidc", err)
		return
	}
	skipAudit(r)
	stepCookie(w, r, oidcCookie, token, oidcPath, oidcTTL, http.SameSiteLaxMode)
	url := client.oauth.AuthCodeURL(step.State, oidc.Nonce(step.Nonce), oauth2.S256ChallengeOption(step.Verifier))
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// handleOIDCCallback is GET /api/auth/oidc/callback, where the provider
// sends the browser back. The step must come from this browser's cookie
// and the state must match it; the code is exchanged with the PKCE
// verifier, and the ID token's signature, issuer, audience, expiry and
// nonce are checked. The answer is a page that moves the browser on:
// a redirect would keep the cross-site navigation going, and the session
// cookie, SameSite=Strict, would not be sent with it.
func (p *Panel) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token := cookieValue(r, oidcCookie)
	stepCookie(w, r, oidcCookie, "", oidcPath, 0, http.SameSiteLaxMode)
	c, err := p.Store.TakeChallenge(ctx, token, oidcKind, p.now())
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			p.logger().Error("take oidc step", "err", err)
		}
		p.oidcFailed(w, r, false, "oidc_expired")
		return
	}
	var step oidcStep
	if err := json.Unmarshal(c.Data, &step); err != nil {
		p.oidcFailed(w, r, false, "oidc_expired")
		return
	}
	q := r.URL.Query()
	switch {
	case q.Get("error") != "":
		p.oidcFailed(w, r, step.Link, "oidc_denied")
		return
	case subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(step.State)) != 1:
		p.oidcFailed(w, r, step.Link, "oidc_state")
		return
	}
	client, err := p.oidcClient(ctx)
	if err != nil {
		p.oidcFailed(w, r, step.Link, errOIDCUnavailable)
		return
	}
	claims, issuer, reason := p.exchangeOIDC(ctx, client, q.Get("code"), step)
	if reason != "" {
		p.oidcFailed(w, r, step.Link, reason)
		return
	}
	auditTarget(r, "identity", claims.Subject, claims.Email)
	if step.Link {
		p.finishOIDCLink(w, r, c.Admin, issuer, claims)
		return
	}
	p.finishOIDCLogin(w, r, client.cfg, issuer, claims)
}

// exchangeOIDC trades the code for tokens and checks the ID token. It
// returns the configured claims and the issuer, or the reason it failed.
func (p *Panel) exchangeOIDC(ctx context.Context, client *oidcClient, code string, step oidcStep) (oidcClaims, string, string) {
	ctx, cancel := context.WithTimeout(context.WithValue(ctx, oauth2.HTTPClient, oidcHTTP), oidcTimeout)
	defer cancel()
	tok, err := client.oauth.Exchange(ctx, code, oauth2.VerifierOption(step.Verifier))
	if err != nil {
		p.logger().Warn("OIDC code exchange failed", "err", err)
		return oidcClaims{}, "", "oidc_exchange"
	}
	raw, _ := tok.Extra("id_token").(string)
	id, err := client.verifier.Verify(ctx, raw)
	if err != nil {
		p.logger().Warn("OIDC ID token refused", "err", err)
		return oidcClaims{}, "", "oidc_token"
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(step.Nonce)) != 1 {
		return oidcClaims{}, "", "oidc_nonce"
	}
	var all map[string]any
	if err := id.Claims(&all); err != nil {
		return oidcClaims{}, "", "oidc_token"
	}
	claims := readClaims(client.cfg, id.Subject, all)
	if !domainAllowed(client.cfg, claims) {
		return claims, "", "oidc_domain"
	}
	return claims, id.Issuer, ""
}

// handleOIDCUnlink is DELETE /api/me/oidc/{id}.
func (p *Panel) handleOIDCUnlink(w http.ResponseWriter, r *http.Request) {
	if !p.recent(w, r) {
		return
	}
	guard, err := p.passwordlessGuard(r.Context())
	if err != nil {
		p.fail(w, "read sign-in settings", err)
		return
	}
	err = p.Store.UnlinkIdentity(r.Context(), principalFrom(r.Context()).Admin, r.PathValue("id"), guard)
	if errors.Is(err, store.ErrNoOwnerSignIn) {
		writeError(w, http.StatusConflict, errNoOwnerSignIn)
		return
	}
	if p.storeOK(w, "unlink identity", err) {
		w.WriteHeader(http.StatusNoContent)
	}
}

// oidcFailed records a failed OIDC step and sends the browser to the
// sign-in page, or for a link to the account page, with the reason.
func (p *Panel) oidcFailed(w http.ResponseWriter, r *http.Request, link bool, reason string) {
	auditDetail(r, "reason", reason)
	auditEvent(r, "auth.oidc_failed")
	if link {
		movePage(w, "/account?error="+reason)
		return
	}
	movePage(w, loginPage+"?error="+reason)
}

var movePageHTML = template.Must(template.New("move").Parse(`<!doctype html>
<meta charset="utf-8"><meta http-equiv="refresh" content="0;url={{.}}"><title>Veil</title>
<p><a href="{{.}}">Continue to the Veil console</a></p>
`))

// movePage answers a page that sends the browser to the same-origin path
// to, as a same-site navigation.
func movePage(w http.ResponseWriter, to string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusOK)
	_ = movePageHTML.Execute(w, to)
}
