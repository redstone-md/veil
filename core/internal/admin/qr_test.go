// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package admin

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	gzqr "github.com/makiuchi-d/gozxing/qrcode"

	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/users"
)

// issuedLink is the part of a key-issuing response the page renders.
type issuedLink struct {
	ID         string `json:"id"`
	PrivkeyB64 string `json:"privkey_b64"`
	Link       string `json:"link"`
	LinkQRPNG  []byte `json:"link_qr_png"`
}

func newLinkServer(t *testing.T, transports ...TransportInfo) *Server {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "users.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	srv, _ := crypto.GenerateKeypair()
	return &Server{store: store, serverInfo: &ServerInfo{
		StaticPubkeyB64: base64.StdEncoding.EncodeToString(srv.Public),
		Transports:      transports,
	}}
}

// realisticTransports gives a link as long as a production one: every
// transport, with SNI and path.
var realisticTransports = []TransportInfo{
	{Type: "reality", Addr: "vpn.example.net:443", SNI: "www.microsoft.com"},
	{Type: "wss", Addr: "vpn.example.net:8443", SNI: "cdn.example.net", Path: "/ws/updates"},
	{Type: "quic", Addr: "vpn.example.net:18443"},
	{Type: "masque", Addr: "vpn.example.net:18444", Path: "/.well-known/masque/udp/{target_host}/{target_port}/"},
}

func post(t *testing.T, h http.HandlerFunc, path, body string) issuedLink {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("POST %s: %d %s", path, rec.Code, rec.Body)
	}
	var out issuedLink
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// decodeQR reads the text a phone camera would get from the PNG.
func decodeQR(t *testing.T, pngBytes []byte) string {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("not a PNG: %v", err)
	}
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		t.Fatal(err)
	}
	res, err := gzqr.NewQRCodeReader().Decode(bmp, nil)
	if err != nil {
		t.Fatalf("QR does not decode: %v", err)
	}
	return res.GetText()
}

func TestIssuedLinkCarriesScannableQR(t *testing.T) {
	s := newLinkServer(t, realisticTransports...)

	created := post(t, s.handleUsers, "/api/users", `{"name":"alice"}`)
	if !strings.HasPrefix(created.Link, "veil://") {
		t.Fatalf("no link issued: %+v", created)
	}
	if got := decodeQR(t, created.LinkQRPNG); got != created.Link {
		t.Fatalf("create: QR decodes to %q, want the link %q", got, created.Link)
	}

	rotated := post(t, s.handleUserOne, "/api/users/"+created.ID+"/regen", `{"pubkey_b64":""}`)
	if rotated.Link == "" || rotated.Link == created.Link {
		t.Fatalf("regen issued no new link: %+v", rotated)
	}
	if got := decodeQR(t, rotated.LinkQRPNG); got != rotated.Link {
		t.Fatalf("regen: QR decodes to %q, want the link %q", got, rotated.Link)
	}
}

// A link too long for a QR code is still issued as text, and the failure
// is logged without the link: it carries the user's private key.
func TestOversizedLinkKeepsKeyOutOfLog(t *testing.T) {
	var log bytes.Buffer
	transports := make([]TransportInfo, 40)
	for i := range transports {
		transports[i] = TransportInfo{Type: "wss", Addr: "vpn.example.net:443", SNI: "cdn.example.net", Path: "/ws/" + strings.Repeat("x", 40)}
	}
	s := newLinkServer(t, transports...)
	s.logger = slog.New(slog.NewTextHandler(&log, nil))

	created := post(t, s.handleUsers, "/api/users", `{"name":"carol"}`)
	if created.Link == "" || created.LinkQRPNG != nil {
		t.Fatalf("want the link without a QR, got link=%d bytes, qr=%d bytes", len(created.Link), len(created.LinkQRPNG))
	}
	if log.Len() == 0 {
		t.Fatal("QR failure not logged")
	}
	if strings.Contains(log.String(), created.Link[len(created.Link)-40:]) || strings.Contains(log.String(), created.PrivkeyB64) {
		t.Fatalf("log leaks the link or key: %s", log.String())
	}
}

// Text past a QR code's capacity is told apart from other failures, and
// the error does not quote the text, as the library's own does.
func TestQRTooLong(t *testing.T) {
	text := "veil://" + strings.Repeat("A", 4000)
	_, err := qrPNG(text)
	if !errors.Is(err, errQRTooLong) {
		t.Fatalf("err = %v, want errQRTooLong", err)
	}
	if strings.Contains(err.Error(), "AAAA") {
		t.Fatalf("error quotes the text: %.80s", err)
	}
}

// Without a reachable address there is no link, so there is nothing to scan.
func TestNoQRWithoutLink(t *testing.T) {
	s := newLinkServer(t, TransportInfo{Type: "quic", Addr: ":18443"})
	created := post(t, s.handleUsers, "/api/users", `{"name":"bob"}`)
	if created.Link != "" || created.LinkQRPNG != nil {
		t.Fatalf("link or QR issued for a wildcard address: %+v", created)
	}
}
