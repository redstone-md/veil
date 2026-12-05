// Package utlsdial wraps refraction-networking/utls so the WSS
// transport can hand its TLS handshake to a library that mimics a
// real browser's ClientHello on the wire.
//
// Without this, a Veil WSS session is trivially distinguishable from
// browser HTTPS traffic by JA3/JA4 fingerprint regardless of how
// well the application-layer behaviour is masked.
package utlsdial

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	utls "github.com/refraction-networking/utls"

	"github.com/redstone-md/veil/core/internal/transport"
)

// Fingerprint identifies one of the supported browser ClientHello
// presets. The string values match the YAML configuration field.
type Fingerprint string

// Supported fingerprints. The Auto variants follow the refraction
// project's "latest stable" track for the corresponding browser and
// are the recommended default.
const (
	FingerprintNone        Fingerprint = ""
	FingerprintChromeAuto  Fingerprint = "chrome"
	FingerprintFirefoxAuto Fingerprint = "firefox"
	FingerprintSafariAuto  Fingerprint = "safari"
	FingerprintIOSAuto     Fingerprint = "ios"
	FingerprintAndroid11   Fingerprint = "android11"
	FingerprintEdgeAuto    Fingerprint = "edge"
	FingerprintRandomized  Fingerprint = "random"
)

// dialTimeout caps the TCP + TLS handshake duration.
const dialTimeout = 20 * time.Second

// Options parameterises a uTLS dial.
type Options struct {
	// Fingerprint selects the ClientHello preset.
	Fingerprint Fingerprint

	// SNI is the server name advertised in TLS. If empty the
	// caller is expected to derive it from the dial address.
	SNI string

	// InsecureSkipVerify disables certificate validation. Required
	// while the TLS-Reality identity model is not in place.
	InsecureSkipVerify bool

	// NextProtos is the ALPN list. WSS uses {"http/1.1"}; pass nil
	// to omit the ALPN extension.
	NextProtos []string
}

// Dial opens a TCP connection to addr, performs a uTLS handshake
// using opt.Fingerprint, and returns the established connection.
func Dial(ctx context.Context, network, addr string, opt Options) (net.Conn, error) {
	if opt.SNI == "" {
		return nil, errors.New("utlsdial: SNI is required")
	}
	d := transport.NewDialer(dialTimeout)
	tcp, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, fmt.Errorf("utlsdial: tcp: %w", err)
	}

	cfg := &utls.Config{
		ServerName:         opt.SNI,
		InsecureSkipVerify: opt.InsecureSkipVerify,
		NextProtos:         opt.NextProtos,
		MinVersion:         utls.VersionTLS12,
	}

	helloID, err := selectHelloID(opt.Fingerprint)
	if err != nil {
		_ = tcp.Close()
		return nil, err
	}

	uConn := utls.UClient(tcp, cfg, helloID)
	if err := uConn.HandshakeContext(ctx); err != nil {
		_ = tcp.Close()
		return nil, fmt.Errorf("utlsdial: handshake: %w", err)
	}
	return uConn, nil
}

// HelloID maps a fingerprint name to its uTLS ClientHello preset
// (empty = Chrome).
func HelloID(fp Fingerprint) (utls.ClientHelloID, error) { return selectHelloID(fp) }

// Rotation is the pool "fingerprint: rotate" draws from: only presets
// that track current browser releases. Stale ones (iOS 14, OkHttp)
// stay selectable by name but are never picked at random, since an
// outdated hello is exactly what DPI blocks by.
var Rotation = []utls.ClientHelloID{
	utls.HelloChrome_Auto, utls.HelloFirefox_Auto, utls.HelloSafari_Auto,
}

func selectHelloID(fp Fingerprint) (utls.ClientHelloID, error) {
	switch fp {
	// Edge is Chromium and sends Chrome's ClientHello; uTLS's own Edge
	// presets are years old, so "edge" is an alias of "chrome".
	case FingerprintNone, FingerprintChromeAuto, FingerprintEdgeAuto:
		return utls.HelloChrome_Auto, nil
	case FingerprintFirefoxAuto:
		return utls.HelloFirefox_Auto, nil
	case FingerprintSafariAuto:
		return utls.HelloSafari_Auto, nil
	case FingerprintIOSAuto:
		return utls.HelloIOS_Auto, nil
	case FingerprintAndroid11:
		return utls.HelloAndroid_11_OkHttp, nil
	case FingerprintRandomized:
		return utls.HelloRandomizedALPN, nil
	default:
		return utls.ClientHelloID{}, fmt.Errorf("utlsdial: unknown fingerprint %q", fp)
	}
}

// UserAgent returns the User-Agent of the client whose ClientHello
// hello imitates, so HTTP requests sent over that TLS connection tell
// the same story. The version comes from the uTLS preset, so the two
// stay in step whenever uTLS is updated. Unknown clients get Chrome's.
func UserAgent(hello utls.ClientHelloID) string {
	v := hello.Version
	switch hello.Client {
	case utls.HelloFirefox_Auto.Client:
		return "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:" + v + ".0) Gecko/20100101 Firefox/" + v + ".0"
	case utls.HelloSafari_Auto.Client:
		return "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/" + v + " Safari/605.1.15"
	case utls.HelloIOS_Auto.Client:
		return "Mozilla/5.0 (iPhone; CPU iPhone OS " + v + "_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/" + v + ".0 Mobile/15E148 Safari/604.1"
	case utls.HelloAndroid_11_OkHttp.Client:
		return "okhttp/4.12.0"
	case utls.HelloChrome_Auto.Client:
		return chromeUA(v)
	default:
		return chromeUA(utls.HelloChrome_Auto.Version)
	}
}

// chromeUA is Chrome's reduced User-Agent: only the major version is real.
func chromeUA(major string) string {
	return "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" + major + ".0.0.0 Safari/537.36"
}
