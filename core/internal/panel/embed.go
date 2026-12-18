package panel

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed all:web/dist
var webDist embed.FS

// WebAssets is the built single-page app embedded in the binary.
func WebAssets() fs.FS {
	sub, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		panic(err) // the embedded directory is fixed at build time
	}
	return sub
}

const (
	assetsPrefix = "/assets/"
	loginPage    = "/login"
)

// spaHandler serves the single-page app from web: files under /assets/
// (hashed names, cached forever), and index.html for any other page path
// (never cached, so a new build is picked up at once). The app routes on
// the client and shows its own page for a path it does not know, so the
// server keeps no list of the app's routes. A path the server owns (see
// isPagePath) or that names a file is an empty 404.
//
// The pages follow the session, so the app opens on the right screen
// without first asking the API: signed out, every page but /login
// redirects there; signed in, /login redirects home. The app reads its
// starting state from the path it lands on.
func spaHandler(web fs.FS, signedIn func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			notFound(w, r)
			return
		}
		// No other site may frame the app (clickjacking).
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		switch {
		case strings.HasPrefix(r.URL.Path, assetsPrefix):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			serveFile(w, r, web, strings.TrimPrefix(path.Clean(r.URL.Path), "/"))
		case isPagePath(r.URL.Path):
			if to := pageFor(r.URL.Path, signedIn(r)); to != r.URL.Path {
				w.Header().Set("Cache-Control", "no-store")
				http.Redirect(w, r, to, http.StatusFound)
				return
			}
			w.Header().Set("Cache-Control", "no-cache")
			serveFile(w, r, web, "index.html")
		default:
			notFound(w, r)
		}
	})
}

// serverPaths are the roots the server itself answers under; none of them
// is ever a page of the app, whichever listener the request reached.
var serverPaths = []string{strings.TrimSuffix(apiPrefix, "/"), "/sync", metricsPath}

// isPagePath reports whether path may be a page of the app: not under a
// server root, and with no dot in its last segment, which would make it a
// file such as /favicon.ico or a probe such as /.env.
func isPagePath(path string) bool {
	for _, root := range serverPaths {
		if path == root || strings.HasPrefix(path, root+"/") {
			return false
		}
	}
	return !strings.Contains(path[strings.LastIndex(path, "/")+1:], ".")
}

// pageFor is where a request for the page route path belongs: /login while
// signed out, and anywhere but /login once signed in.
func pageFor(path string, signedIn bool) string {
	switch {
	case !signedIn:
		return loginPage
	case path == loginPage:
		return "/"
	default:
		return path
	}
}

// serveFile writes the regular file name from web, or an empty 404.
func serveFile(w http.ResponseWriter, r *http.Request, web fs.FS, name string) {
	if !fs.ValidPath(name) {
		w.Header().Del("Cache-Control")
		notFound(w, r)
		return
	}
	data, err := fs.ReadFile(web, name)
	if err != nil { // missing, or a directory
		w.Header().Del("Cache-Control")
		notFound(w, r)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
