package panel

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"strings"
	"time"
)

const (
	readHeaderTimeout = 10 * time.Second
	readTimeout       = 30 * time.Second // request bodies are at most 1 MiB
	writeTimeout      = 60 * time.Second // room for a full snapshot to a slow node
	idleTimeout       = 120 * time.Second
	maxHeaderBytes    = 64 << 10
	shutdownTimeout   = 5 * time.Second
	syncPrefix        = "/sync/v1/"
	apiPrefix         = "/api/"
)

// ServeOptions says where the panel listens. TLS secures Listen. UIListen,
// when set, is a plain-HTTP address that alone serves the API, the app and
// /metrics, leaving Listen with the node sync API only; PublicMetrics then
// serves /metrics on Listen as well.
type ServeOptions struct {
	Listen        string
	UIListen      string
	TLS           *tls.Config
	PublicMetrics bool
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

// prefixRoute sends requests whose path starts with prefix to handler.
type prefixRoute struct {
	prefix  string
	handler http.Handler
}

// routeByPrefix dispatches on the first matching prefix and sends the rest to
// fallback. Unlike ServeMux it never redirects or writes a body of its own.
func routeByPrefix(fallback http.Handler, routes ...prefixRoute) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, rt := range routes {
			if strings.HasPrefix(r.URL.Path, rt.prefix) {
				rt.handler.ServeHTTP(w, r)
				return
			}
		}
		fallback.ServeHTTP(w, r)
	})
}

// cleanPathsOnly answers an empty 404 to any request whose decoded path is not
// in canonical form (double slashes, dot segments), so no route sees it and
// ServeMux never redirects. A trailing slash is canonical.
func cleanPathsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clean := path.Clean(r.URL.Path)
		if strings.HasSuffix(r.URL.Path, "/") && clean != "/" {
			clean += "/"
		}
		if clean != r.URL.Path {
			notFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handlers builds the public handler and, when split, the UI handler.
// Unsplit, the public handler serves everything and ui is nil. Split, the
// public handler serves /metrics only with publicMetrics, and answers
// every other path an empty 404 so it reveals nothing to scanners. Where
// the app is served, any other page path opens it (see spaHandler).
func (p *Panel) handlers(web fs.FS, split, publicMetrics bool) (public, ui http.Handler) {
	sync := prefixRoute{syncPrefix, p.countSync(p.syncHandler())}
	api := prefixRoute{apiPrefix, p.apiHandler()}
	metrics := prefixRoute{metricsPath, p.metricsHandler()}
	spa := spaHandler(web, p.hasSession)
	if split {
		publicRoutes := []prefixRoute{sync}
		if publicMetrics {
			publicRoutes = append(publicRoutes, metrics)
		}
		return cleanPathsOnly(routeByPrefix(http.HandlerFunc(notFound), publicRoutes...)),
			cleanPathsOnly(routeByPrefix(spa, api, metrics))
	}
	return cleanPathsOnly(routeByPrefix(spa, sync, api, metrics)), nil
}

// Serve runs the panel until ctx is done: the listeners and the rate
// sampler, and while this replica leads (see store.Store.Lead) the
// maintenance and the notification dispatcher. It then drains in-flight requests for up to
// shutdownTimeout.
func (p *Panel) Serve(ctx context.Context, web fs.FS, o ServeOptions) error {
	publicH, uiH := p.handlers(web, o.UIListen != "", o.PublicMetrics)

	servers := []*http.Server{newHTTPServer(publicH)}
	lns := make([]net.Listener, 0, 2)
	closeAll := func() {
		for _, ln := range lns {
			ln.Close()
		}
	}

	ln, err := net.Listen("tcp", o.Listen)
	if err != nil {
		return err
	}
	lns = append(lns, tls.NewListener(ln, o.TLS))
	if uiH != nil {
		uiLn, err := net.Listen("tcp", o.UIListen)
		if err != nil {
			closeAll()
			return err
		}
		lns = append(lns, uiLn)
		servers = append(servers, newHTTPServer(uiH))
	}

	go p.Store.Lead(ctx, p.logger(), p.runLeader)
	go p.RunSampler(ctx)

	errs := make(chan error, len(servers))
	for i, srv := range servers {
		go func() { errs <- srv.Serve(lns[i]) }()
	}

	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errs:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	for _, srv := range servers {
		if err := srv.Shutdown(shutdownCtx); err != nil && serveErr == nil {
			serveErr = fmt.Errorf("shutdown: %w", err)
		}
	}
	if errors.Is(serveErr, http.ErrServerClosed) {
		return nil
	}
	return serveErr
}

func newHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}
