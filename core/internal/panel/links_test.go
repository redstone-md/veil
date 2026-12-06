package panel

import (
	"bytes"
	"testing"

	"github.com/redstone-md/veil/core/internal/panelsync"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

func TestLinkForUsesRemoteAddrWhenNoPublicHost(t *testing.T) {
	info := realityNode()
	info.PublicHost = ""
	info.Transports = append(info.Transports, panelsync.Transport{Type: "wss", Addr: "cdn.example:8443", SNI: "cdn.example", Path: "/ws"})

	link, err := linkFor(info, "203.0.113.5:40000", "cHJpdg==")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := sharelink.Decode(link)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Servers) != 2 || cfg.Servers[0].Addr != "203.0.113.5:443" || cfg.Servers[1].Addr != "cdn.example:8443" {
		t.Errorf("servers: %+v", cfg.Servers)
	}
	if cfg.Servers[0].Fingerprint != "rotate" || cfg.StaticKeyInlineB64 != "cHJpdg==" || cfg.ServerStaticKeyB64 != info.StaticPubkeyB64 {
		t.Errorf("config: %+v", cfg)
	}
}

func TestLinkForWithoutReachableTransport(t *testing.T) {
	info := realityNode()
	info.PublicHost = ""
	if _, err := linkFor(info, "", "k"); err == nil {
		t.Error("link built with no host to reach the node at")
	}
}

func TestQRPNGRendersAndNeverQuotesText(t *testing.T) {
	img, err := qrPNG("veil://abc")
	if err != nil || !bytes.HasPrefix(img, []byte("\x89PNG")) {
		t.Fatalf("png: %v", err)
	}
	secret := string(bytes.Repeat([]byte("S3CRET"), 1000))
	_, err = qrPNG(secret)
	if err != errQRTooLong || bytes.Contains([]byte(err.Error()), []byte("S3CRET")) {
		t.Errorf("err: %v", err)
	}
}
