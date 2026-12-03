package utlsdial

import (
	"net"
	"slices"
	"strings"
	"testing"

	utls "github.com/refraction-networking/utls"
)

// buildHello marshals the ClientHello hello would send, without a peer.
func buildHello(t *testing.T, hello utls.ClientHelloID) *utls.PubClientHelloMsg {
	t.Helper()
	c, peer := net.Pipe()
	t.Cleanup(func() { _ = c.Close(); _ = peer.Close() })
	u := utls.UClient(c, &utls.Config{ServerName: "example.com"}, hello)
	if err := u.BuildHandshakeState(); err != nil {
		t.Fatalf("%s %s: build hello: %v", hello.Client, hello.Version, err)
	}
	return u.HandshakeState.Hello
}

func TestEveryFingerprintBuildsAHello(t *testing.T) {
	for _, fp := range []Fingerprint{
		FingerprintNone, FingerprintChromeAuto, FingerprintEdgeAuto, FingerprintFirefoxAuto,
		FingerprintSafariAuto, FingerprintIOSAuto, FingerprintAndroid11, FingerprintRandomized,
	} {
		hello, err := HelloID(fp)
		if err != nil {
			t.Fatalf("%q: %v", fp, err)
		}
		if got := buildHello(t, hello).ServerName; got != "example.com" {
			t.Errorf("%q: SNI = %q", fp, got)
		}
	}
	if _, err := HelloID("netscape"); err == nil {
		t.Error("unknown fingerprint accepted")
	}
}

// Reality requires TLS 1.3, and current browsers all offer the
// post-quantum hybrid; a rotation member without either is stale.
func TestRotationIsCurrent(t *testing.T) {
	for _, hello := range Rotation {
		h := buildHello(t, hello)
		if !slices.Contains(h.SupportedVersions, utls.VersionTLS13) {
			t.Errorf("%s %s: no TLS 1.3", hello.Client, hello.Version)
		}
		if !slices.ContainsFunc(h.KeyShares, func(k utls.KeyShare) bool { return k.Group == utls.X25519MLKEM768 }) {
			t.Errorf("%s %s: no X25519MLKEM768 key share", hello.Client, hello.Version)
		}
	}
}

func TestUserAgentFollowsPreset(t *testing.T) {
	for _, hello := range Rotation {
		ua := UserAgent(hello)
		if !strings.Contains(ua, hello.Version) {
			t.Errorf("%s %s: User-Agent %q does not carry the preset version", hello.Client, hello.Version, ua)
		}
	}
	edge, _ := HelloID(FingerprintEdgeAuto)
	if UserAgent(edge) != UserAgent(utls.HelloChrome_Auto) {
		t.Error("edge should present as Chrome")
	}
}
