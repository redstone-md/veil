package panel

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net/http"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/qr"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// errNoKey: the panel holds no private key for a user, as for the users a
// server hands over when it starts running its panel (see
// store.ImportLocalUsers), until the key is reset. errNoPrivateKey is its
// code.
var errNoKey = errors.New("the panel holds no private key for the user")

const errNoPrivateKey = "no_private_key"

// privateKey unseals u's private key, or is errNoKey.
func (p *Panel) privateKey(u store.User) ([]byte, error) {
	if len(u.PrivkeySealed) == 0 {
		return nil, errNoKey
	}
	return Unseal(p.Secret, u.PrivkeySealed)
}

// linkFor builds the veil:// link for a user's private key carrying nodes,
// each with its own endpoints and key.
func linkFor(nodes []config.ClientNode, privB64 string) (string, error) {
	return sharelink.Encode(&config.ClientConfig{Nodes: nodes, StaticKeyInlineB64: privB64})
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

// handleUserLink answers GET /api/users/{id}/link: one link carrying every
// node of the user's groups that clients can connect through, in group order
// and then node order. 409 no_private_key for a user the panel holds no key
// of, and no_nodes when there is no node.
func (p *Panel) handleUserLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := p.Store.GetUser(ctx, objectScope(r), r.PathValue("id"))
	if !p.storeOK(w, "get user", err) {
		return
	}
	priv, err := p.privateKey(u)
	if !p.writeOK(w, "unseal user key", err) {
		return
	}
	dir, err := p.directory(ctx)
	if err != nil {
		p.fail(w, "build directory", err)
		return
	}
	nodes := dir.Nodes(u.Groups)
	if len(nodes) == 0 {
		writeError(w, http.StatusConflict, errNoNodes)
		return
	}
	link, err := linkFor(nodes, base64.StdEncoding.EncodeToString(priv))
	if err != nil {
		p.fail(w, "build link", err)
		return
	}
	img, err := qrPNG(link)
	if err != nil { // the link text is still usable without its QR
		p.logger().Warn("link QR code failed", "err", err, "link_len", len(link))
	}
	writeJSON(w, http.StatusOK, userLink{link, img})
}

// userLink is a user's link and its QR code, a PNG, absent when the link
// is too long for one.
type userLink struct {
	Link  string `json:"link"`
	QRPNG []byte `json:"qr_png,omitempty"`
}
