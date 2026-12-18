package nodectl_test

import (
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/applog"
	"github.com/redstone-md/veil/core/internal/nodectl"
)

func TestTailRedactsAddressesAndSecrets(t *testing.T) {
	for _, tc := range []struct {
		name, line, want string
	}{
		{"client address",
			`level=DEBUG msg="reality auth miss" sni=a.example remote=203.0.113.7:5555`,
			`level=DEBUG msg="reality auth miss" sni=a.example remote=<redacted>`},
		{"addresses inside an error",
			`level=WARN msg="read failed" err="read tcp 198.51.100.2:443->203.0.113.7:5555: i/o timeout"`,
			`level=WARN msg="read failed" err="read tcp <redacted>-><redacted>: i/o timeout"`},
		{"dial error ending in a colon",
			`err="dial tcp 203.0.113.7:443: connect: connection refused"`,
			`err="dial tcp <redacted>: connect: connection refused"`},
		{"IPv6 with a port", `remote=[2001:db8::7]:5555`, `remote=<redacted>`},
		{"bare IPv6", `client 2001:db8:0:1::7 left`, `client <redacted> left`},
		{"IPv4-mapped IPv6", `peer ::ffff:203.0.113.7 left`, `peer <redacted> left`},
		{"destination", `target=example.com:443 user=u1`, `target=<redacted> user=u1`},
		{"secret suffix", `client_secret=abc node_secret="x y"`, `client_secret=<redacted> node_secret=<redacted>`},
		{"token suffix", `join_token=abc.def token=xyz`, `join_token=<redacted> token=<redacted>`},
		{"password", `password=hunter2`, `password=<redacted>`},
		{"join token in text", `joined with vjt1.abc_DEF-1=`, `joined with <redacted>`},
		{"time, version and wildcard listeners stay",
			`time=2026-12-18T10:15:30.123+03:00 level=INFO msg=listening addr=[::]:443 other=0.0.0.0:8443 local=127.0.0.1:9 version=v0.8.1`,
			`time=2026-12-18T10:15:30.123+03:00 level=INFO msg=listening addr=[::]:443 other=0.0.0.0:8443 local=127.0.0.1:9 version=v0.8.1`},
		{"not an address", `uptime=12:30:45 mac=de:ad:be:ef:00:01 n=999.1.1.1`, `uptime=12:30:45 mac=de:ad:be:ef:00:01 n=999.1.1.1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := applog.New(nodectl.JournalBytes)
			_, _ = j.Write([]byte(tc.line + "\n"))
			if got := strings.TrimSuffix(nodectl.Tail(j, 0), "\n"); got != tc.want {
				t.Fatalf("\n got %s\nwant %s", got, tc.want)
			}
		})
	}
}
