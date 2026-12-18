package update

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// The verifier Signature returns caches Sigstore's trusted root where the
// client says, so a service without a writable home keeps it in its state
// directory; by default it goes under the user's home, where cosign keeps
// it too.
func TestSigstoreCacheFollowsTheClient(t *testing.T) {
	dir := t.TempDir()
	c := New("")
	c.SigstoreCache = dir
	c.HTTPClient = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader([]byte("{}"))), Request: req}, nil
	})}
	r := &Release{TagName: "v1.0.0", Assets: []Asset{{Name: "veil.sigstore", DownloadURL: "https://dl.test/veil.sigstore"}}}
	sig, err := c.Signature(context.Background(), r, &Asset{Name: "veil"})
	if err != nil {
		t.Fatal(err)
	}
	if got := sig.tufOptions().CachePath; got != dir {
		t.Fatalf("cache = %s, want the client's %s", got, dir)
	}

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got, want := (CosignVerifier{}).tufOptions().CachePath, filepath.Join(home, ".sigstore", "root"); got != want {
		t.Fatalf("default cache = %s, want %s", got, want)
	}
}
