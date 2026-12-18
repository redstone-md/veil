package panel

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

const testClientID = "veil-panel"

// fakeIdP is an OpenID Connect provider in the test process: discovery,
// a JWKS with one RSA key, and a token endpoint that checks the PKCE
// verifier and answers the ID token the test arranged for the code.
type fakeIdP struct {
	srv *httptest.Server
	key *rsa.PrivateKey
	// slash makes the issuer end in "/", as Auth0's does.
	slash bool
	mu    sync.Mutex
	// codes maps an authorization code to its PKCE challenge and claims.
	codes map[string]issued
	// held, when set, holds discovery requests back (see holdDiscovery).
	held *discoveryHold
}

// discoveryHold announces each held discovery request on arrived and lets
// them through once release is closed.
type discoveryHold struct {
	arrived chan struct{}
	release chan struct{}
}

type issued struct {
	challenge string
	claims    map[string]any
}

func newFakeIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp := &fakeIdP{key: key, codes: map[string]issued{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		idp.mu.Lock()
		hold := idp.held
		idp.mu.Unlock()
		if hold != nil {
			hold.arrived <- struct{}{}
			select {
			case <-hold.release:
			case <-r.Context().Done():
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"issuer": idp.issuer(), "authorization_endpoint": idp.srv.URL + "/auth", "token_endpoint": idp.srv.URL + "/token",
			"jwks_uri": idp.srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
			"response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		pub := idp.key.PublicKey
		writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "kid": "k1", "alg": "RS256", "use": "sig",
			"n": b64.EncodeToString(pub.N.Bytes()), "e": b64.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		}}})
	})
	mux.HandleFunc("POST /token", idp.token)
	idp.srv = httptest.NewServer(mux)
	t.Cleanup(idp.srv.Close)
	return idp
}

// holdDiscovery makes discovery requests wait, as a slow provider's do,
// until the test calls release; each one that arrives is announced on the
// returned channel.
func (idp *fakeIdP) holdDiscovery(t *testing.T) (arrived <-chan struct{}, release func()) {
	t.Helper()
	h := &discoveryHold{arrived: make(chan struct{}, 16), release: make(chan struct{})}
	idp.mu.Lock()
	idp.held = h
	idp.mu.Unlock()
	var once sync.Once
	release = func() { once.Do(func() { close(h.release) }) }
	t.Cleanup(release)
	return h.arrived, release
}

// issuer is the provider's issuer identifier.
func (idp *fakeIdP) issuer() string {
	if idp.slash {
		return idp.srv.URL + "/"
	}
	return idp.srv.URL
}

// token answers a code exchange when the verifier hashes to the code's
// challenge.
func (idp *fakeIdP) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	idp.mu.Lock()
	got, ok := idp.codes[r.PostForm.Get("code")]
	delete(idp.codes, r.PostForm.Get("code"))
	idp.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || b64.EncodeToString(sum[:]) != got.challenge {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": "at", "token_type": "Bearer", "expires_in": 300, "id_token": idp.sign(got.claims),
	})
}

// sign makes an RS256 JWT of claims.
func (idp *fakeIdP) sign(claims map[string]any) string {
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "k1", "typ": "JWT"})
	body, _ := json.Marshal(claims)
	input := b64.EncodeToString(head) + "." + b64.EncodeToString(body)
	sum := sha256.Sum256([]byte(input))
	sig, _ := rsa.SignPKCS1v15(rand.Reader, idp.key, crypto.SHA256, sum[:])
	return input + "." + b64.EncodeToString(sig)
}

// authorize stands for the provider's sign-in page: for the panel's
// authorization URL it issues a code whose ID token carries claims, with
// the nonce of the URL unless claims set one, and returns the callback
// query the browser would come back with.
func (idp *fakeIdP) authorize(t *testing.T, authURL string, claims map[string]any) url.Values {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != testClientID || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("authorization URL %s", authURL)
	}
	all := map[string]any{
		"iss": idp.issuer(), "aud": testClientID, "sub": "user-1", "nonce": q.Get("nonce"),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
	for k, v := range claims {
		all[k] = v
	}
	code := "code-" + q.Get("state")
	idp.mu.Lock()
	idp.codes[code] = issued{challenge: q.Get("code_challenge"), claims: all}
	idp.mu.Unlock()
	return url.Values{"code": {code}, "state": {q.Get("state")}}
}
