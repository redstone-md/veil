package panel

import (
	"errors"
	"net"
	"net/url"
	"strings"

	"github.com/go-webauthn/webauthn/webauthn"
)

// ConsoleURLFor is the URL operators open the console at: explicit when
// set (a reverse proxy in front of the UI listener), else
// http://localhost:<port> for a UI listener on a loopback or every address
// (reached through an SSH forward), http://<host>:<port> for one on
// another address, and the public URL when the public listener serves the
// console. Passkeys and the OIDC redirect are bound to it.
func ConsoleURLFor(explicit, publicURL, uiListen string) string {
	if explicit != "" {
		return strings.TrimRight(explicit, "/")
	}
	if uiListen == "" {
		return strings.TrimRight(publicURL, "/")
	}
	host, port, err := net.SplitHostPort(uiListen)
	if err != nil {
		return ""
	}
	if ip := net.ParseIP(host); host == "" || host == "localhost" || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified())) {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// errPasskeysUnavailable: browsers offer WebAuthn only on an https://
// origin or http://localhost, and only for a domain name.
var errPasskeysUnavailable = errors.New("panel: passkeys need the console on https:// or http://localhost")

// consoleOrigin returns the console URL's origin and host name.
func (p *Panel) consoleOrigin() (origin, host string, err error) {
	raw := p.ConsoleURL
	if raw == "" {
		raw = p.PublicURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", "", errors.New("panel: no console URL")
	}
	return u.Scheme + "://" + u.Host, u.Hostname(), nil
}

// relyingParty is the WebAuthn configuration for the console's origin:
// the relying party ID is its host name, so a passkey made on one console
// URL does not work on another.
func (p *Panel) relyingParty() (*webauthn.WebAuthn, error) {
	origin, host, err := p.consoleOrigin()
	if err != nil {
		return nil, errPasskeysUnavailable
	}
	if net.ParseIP(host) != nil || (strings.HasPrefix(origin, "http://") && host != "localhost") {
		return nil, errPasskeysUnavailable
	}
	return webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: "Veil panel", RPOrigins: []string{origin},
	})
}
