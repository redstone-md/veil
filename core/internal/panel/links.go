package panel

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net"
	"net/http"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

var errNoTransport = errors.New("panel: node has no reachable transport")

const msgNoLinkNode = "no node can serve links yet"

// linkFor builds the veil:// link for a user's private key from what a node
// reported about itself. A transport listening on a wildcard host is reached
// at info.PublicHost, or else at the address the node polled from when that
// address is public.
func linkFor(info panelsync.NodeInfo, remoteAddr, privB64 string) (string, error) {
	if info.StaticPubkeyB64 == "" {
		return "", errNoTransport
	}
	fallback := info.PublicHost
	if fallback == "" {
		fallback = publicHostOf(remoteAddr)
	}
	cfg := config.ClientConfig{
		ServerStaticKeyB64: info.StaticPubkeyB64,
		StaticKeyInlineB64: privB64,
	}
	for _, t := range info.Transports {
		addr := t.Addr
		if !reachable(addr) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil || fallback == "" {
				continue
			}
			addr = net.JoinHostPort(fallback, port)
		}
		cs := config.ClientServer{Type: config.TransportType(t.Type), Addr: addr, SNI: t.SNI, Path: t.Path}
		if cs.Type == config.TransportReality {
			cs.Fingerprint = "rotate"
		}
		cfg.Servers = append(cfg.Servers, cs)
	}
	if len(cfg.Servers) == 0 {
		return "", errNoTransport
	}
	return sharelink.Encode(&cfg)
}

// publicHostOf returns the host of a poll's source address, or "" when it is
// loopback, private or link-local. Such an address is what the panel sees
// behind Docker NAT or beside the node, and clients could not dial it.
func publicHostOf(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return ""
	}
	return host
}

// reachable reports whether a client could dial addr: it names a host,
// not a wildcard listen such as ":443" or "0.0.0.0:443".
func reachable(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsUnspecified()
}

// errQRTooLong: the text does not fit the largest QR code. qr.Encode
// with qr.Auto fails only for that, and its own error quotes the text,
// which for a share link carries the user's private key.
var errQRTooLong = errors.New("too long for a QR code")

// qrPNG renders text as a QR code PNG: black modules on white, with the
// four-module quiet zone scanners need to find the code. Its errors
// never quote text.
func qrPNG(text string) ([]byte, error) {
	code, err := qr.Encode(text, qr.M, qr.Auto)
	if err != nil {
		return nil, errQRTooLong
	}
	const quiet, px = 4, 4 // margin in modules, pixels per module
	n := code.Bounds().Dx()
	scaled, err := barcode.Scale(code, n*px, n*px)
	if err != nil {
		return nil, err
	}
	side := (n + 2*quiet) * px
	img := image.NewGray(image.Rect(0, 0, side, side))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, scaled.Bounds().Add(image.Pt(quiet*px, quiet*px)), scaled, image.Point{}, draw.Src)
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// handleUserLink answers GET /api/users/{id}/link?node={id}: the user's link
// for the named node, or for the first online node that can serve one.
func (p *Panel) handleUserLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := p.Store.GetUser(ctx, r.PathValue("id"))
	if !p.storeOK(w, "get user", err) {
		return
	}
	priv, err := Unseal(p.Secret, u.PrivkeySealed)
	if err != nil {
		p.fail(w, "unseal user key", err)
		return
	}
	privB64 := base64.StdEncoding.EncodeToString(priv)

	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		p.fail(w, "list nodes", err)
		return
	}
	var candidates []store.Node
	if want := r.URL.Query().Get("node"); want != "" {
		for _, n := range nodes {
			if n.ID == want {
				candidates = append(candidates, n)
			}
		}
		if len(candidates) == 0 {
			w.WriteHeader(http.StatusNotFound)
			return
		}
	} else {
		for _, n := range nodes {
			if p.online(n) {
				candidates = append(candidates, n)
			}
		}
	}
	for _, n := range candidates {
		if n.Info == nil {
			continue
		}
		link, err := linkFor(*n.Info, n.RemoteAddr, privB64)
		if errors.Is(err, errNoTransport) {
			continue
		}
		if err != nil {
			p.fail(w, "build link", err)
			return
		}
		img, err := qrPNG(link)
		if err != nil { // the link text is still usable without its QR
			p.logger().Warn("link QR code failed", "err", err, "link_len", len(link))
		}
		writeJSON(w, http.StatusOK, struct {
			NodeID string `json:"node_id"`
			Link   string `json:"link"`
			QRPNG  []byte `json:"qr_png,omitempty"`
		}{n.ID, link, img})
		return
	}
	writeError(w, http.StatusConflict, msgNoLinkNode)
}
