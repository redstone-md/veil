package serve

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/update"
)

// main logs through a text handler on stderr; the panel's logs command
// reads the journal, which must get the same lines, from slog and from the
// log package alike, once each.
func TestServerLogReachesJournal(t *testing.T) {
	prev, prevOut, prevFlags := slog.Default(), log.Writer(), log.Flags()
	t.Cleanup(func() {
		slog.SetDefault(prev)
		log.SetOutput(prevOut)
		log.SetFlags(prevFlags)
	})
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))

	keepLogsInJournal()
	slog.Info("journal probe from slog")
	log.Print("journal probe from log")

	got := journal.Snapshot()
	for _, line := range []string{"journal probe from slog", "journal probe from log"} {
		if n := strings.Count(got, line); n != 1 {
			t.Errorf("journal holds %q %d times, want once", line, n)
		}
	}
}

// fakeReleases serves a GitHub release with the given tag and assets, the
// latter named by file and fetched from https://dl.test/<name>.
func fakeReleases(tag string, assets map[string][]byte) *update.Client {
	r := update.Release{TagName: tag}
	for name := range assets {
		r.Assets = append(r.Assets, update.Asset{Name: name, DownloadURL: "https://dl.test/" + name})
	}
	release, _ := json.Marshal(r)
	c := update.New("")
	c.HTTPClient = &http.Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		body, ok := release, req.URL.Host == "api.github.com"
		if !ok {
			body, ok = assets[strings.TrimPrefix(req.URL.Path, "/")]
		}
		code := http.StatusOK
		if !ok {
			code = http.StatusNotFound
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
	})}
	return c
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// A panel's update command installs only a newer release, and only one
// whose asset carries a valid signature by the release workflow.
func TestInstallLatestNeedsANewerSignedRelease(t *testing.T) {
	asset, err := update.AssetForPlatform(&update.Release{Assets: []update.Asset{
		{Name: "veil-" + runtime.GOOS + "-" + runtime.GOARCH}, {Name: "veil-" + runtime.GOOS + "-" + runtime.GOARCH + ".exe"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	binary := []byte("new veil")
	sum := sha256.Sum256(binary)
	checksums := []byte(hex.EncodeToString(sum[:]) + "  " + asset.Name + "\n")
	for _, tc := range []struct {
		name, tag, current, want string
		assets                   map[string][]byte
	}{
		{"unsigned", "v0.9.0", "v0.8.1", "signature",
			map[string][]byte{asset.Name: binary, "checksums.txt": checksums}},
		{"bad signature", "v0.9.0", "v0.8.1", "cosign",
			map[string][]byte{asset.Name: binary, "checksums.txt": checksums, asset.Name + ".sigstore": []byte("{}")}},
		{"development build", "v0.9.0", "dev", "not a release", nil},
		{"older release", "v0.8.0", "v0.8.1", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "veil")
			if err := os.WriteFile(target, []byte("old veil"), 0o755); err != nil {
				t.Fatal(err)
			}
			tag, err := installLatest(context.Background(), fakeReleases(tc.tag, tc.assets), tc.current, target)
			if tag != "" || (tc.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("installLatest = %q, %v; want nothing installed and an error about %q", tag, err, tc.want)
			}
			if got, _ := os.ReadFile(target); string(got) != "old veil" {
				t.Fatalf("target holds %q", got)
			}
		})
	}
}
