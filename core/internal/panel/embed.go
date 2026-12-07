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

// spaRoutes are the client-side routes that all serve index.html.
var spaRoutes = map[string]bool{"/": true, "/users": true, "/nodes": true, "/login": true}

const assetsPrefix = "/assets/"

// spaHandler serves the single-page app from web: index.html for the app's
// routes (never cached, so a new build is picked up at once) and files under
// /assets/ (hashed names, cached forever). Everything else is an empty 404.
func spaHandler(web fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			notFound(w, r)
			return
		}
		// No other site may frame the app (clickjacking).
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		switch {
		case spaRoutes[r.URL.Path]:
			w.Header().Set("Cache-Control", "no-cache")
			serveFile(w, r, web, "index.html")
		case strings.HasPrefix(r.URL.Path, assetsPrefix):
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			serveFile(w, r, web, strings.TrimPrefix(path.Clean(r.URL.Path), "/"))
		default:
			notFound(w, r)
		}
	})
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
