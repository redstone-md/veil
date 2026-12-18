package panel

import (
	"bytes"
	"errors"
	"image/png"
	"strings"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	gzqr "github.com/makiuchi-d/gozxing/qrcode"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// productionNode reports every transport, with SNI and path, so its links are
// as long as real ones.
func productionNode() panelsync.NodeInfo {
	return panelsync.NodeInfo{
		PublicHost:      "vpn.example.net",
		StaticPubkeyB64: "c2VydmVyLXN0YXRpYy1rZXk=",
		Transports: []panelsync.Transport{
			{Type: "reality", Addr: ":443", SNI: "www.microsoft.com"},
			{Type: "wss", Addr: ":8443", SNI: "cdn.example.net", Path: "/ws/updates"},
			{Type: "quic", Addr: ":18443"},
			{Type: "masque", Addr: ":18444", Path: "/.well-known/masque/udp/{target_host}/{target_port}/"},
		},
	}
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

var errNoTransport = errors.New("node has no reachable transport")

// linkOf is linkFor for a node that reported info and polled from remoteAddr.
func linkOf(info panelsync.NodeInfo, remoteAddr, privB64 string) (string, error) {
	entry, ok := nodeEntry(store.Node{ID: "n1", Info: &info, RemoteAddr: remoteAddr}, "G", time.Now())
	if !ok {
		return "", errNoTransport
	}
	return linkFor([]config.ClientNode{entry}, privB64)
}

func TestLinkForUsesRemoteAddrWhenNoPublicHost(t *testing.T) {
	info := realityNode()
	info.PublicHost = ""
	info.Transports = append(info.Transports, panelsync.Transport{Type: "wss", Addr: "cdn.example:8443", SNI: "cdn.example", Path: "/ws"})

	link, err := linkOf(info, "203.0.113.5:40000", "cHJpdg==")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := sharelink.Decode(link)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Nodes) != 1 {
		t.Fatalf("nodes: %+v", cfg.Nodes)
	}
	node := cfg.Nodes[0]
	if len(node.Servers) != 2 || node.Servers[0].Addr != "203.0.113.5:443" || node.Servers[1].Addr != "cdn.example:8443" {
		t.Errorf("servers: %+v", node.Servers)
	}
	if node.Servers[0].Fingerprint != "rotate" || cfg.StaticKeyInlineB64 != "cHJpdg==" || node.ServerStaticKeyB64 != info.StaticPubkeyB64 {
		t.Errorf("config: %+v", cfg)
	}
}

// A node that listens on wildcard addresses and has no host to reach it at
// cannot serve a link: the client would have nothing to dial.
func TestLinkForWithoutReachableTransport(t *testing.T) {
	info := realityNode()
	info.PublicHost = ""
	info.Transports = []panelsync.Transport{
		{Type: "reality", Addr: "0.0.0.0:443"},
		{Type: "quic", Addr: ":18443"},
		{Type: "quic", Addr: "[::]:18443"},
	}
	if _, err := linkOf(info, "", "k"); !errors.Is(err, errNoTransport) {
		t.Errorf("err = %v, want errNoTransport", err)
	}
}

// The address a node polled from is only a usable fallback when it is
// public. Behind Docker NAT or with panel and node side by side it is a
// private or loopback address, and a link pointing there would fail on
// every client.
func TestLinkForIgnoresNonPublicPollAddress(t *testing.T) {
	info := realityNode()
	info.PublicHost = ""
	for _, remote := range []string{"127.0.0.1:40000", "[::1]:40000", "172.17.0.1:40000", "10.0.0.5:40000", "192.168.1.9:40000", "169.254.1.1:40000", "[fe80::1]:40000"} {
		if _, err := linkOf(info, remote, "k"); !errors.Is(err, errNoTransport) {
			t.Errorf("polled from %s: err = %v, want errNoTransport", remote, err)
		}
	}
	// A public_host the operator set is used as given.
	info.PublicHost = "10.0.0.5"
	if _, err := linkOf(info, "127.0.0.1:40000", "k"); err != nil {
		t.Errorf("explicit public_host: %v", err)
	}
}

// A production-length link decodes and its QR code scans back to the same text.
func TestProductionLinkValidatesAndScans(t *testing.T) {
	link, err := linkOf(productionNode(), "203.0.113.5:40000", "cHJpdg==")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := sharelink.Decode(link)
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	img, err := qrPNG(link)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeQR(t, img); got != link {
		t.Fatalf("QR decodes to %q, want the link %q", got, link)
	}
}

// Text past a QR code's capacity is told apart from other failures, and the
// error does not quote the text, as the library's own does.
func TestQRTooLong(t *testing.T) {
	_, err := qrPNG("veil://" + strings.Repeat("S3CRET", 1000))
	if !errors.Is(err, errQRTooLong) {
		t.Fatalf("err = %v, want errQRTooLong", err)
	}
	if strings.Contains(err.Error(), "S3CRET") {
		t.Fatalf("error quotes the text: %.80s", err)
	}
}
