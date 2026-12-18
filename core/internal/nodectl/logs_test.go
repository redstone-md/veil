package nodectl_test

import (
	"math"
	"strings"
	"testing"
	"time"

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
		{"IPv4-mapped IPv6 before a full stop", `from ::ffff:1.2.3.4.`, `from <redacted>.`},
		{"IPv6 before a colon", `dial 2001:db8::7: no route`, `dial <redacted>: no route`},
		{"IPv6 ending in :: before a colon", `dial 2001:db8::: no route`, `dial <redacted>: no route`},
		{"IPv6 with a port before a comma", `to [2001:db8::7]:443, again`, `to <redacted>, again`},
		{"IPv6 with a zone", `via fe80::1%eth0 up`, `via <redacted> up`},
		{"IPv6 ending a sentence", `client was 2001:db8::7.`, `client was <redacted>.`},
		{"IPv6 after a colon", `udp:2001:db8::7 closed`, `udp:<redacted> closed`},
		{"IPv6 after a hex word", `via:2001:db8::7: closed`, `vi<redacted>: closed`},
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

// A line crafted to make address candidates long, or numerous, is redacted
// in time linear in its length: four times the line takes well under the
// sixteen times a quadratic scan would, whatever the machine's speed.
func TestTailRedactsCraftedLinesQuickly(t *testing.T) {
	for name, line := range map[string]func(n int) string{
		"colon runs":                  func(n int) string { return strings.Repeat("a:", n/4) + strings.Repeat(":", n/4) },
		"a long zone":                 func(n int) string { return "fe80::1%" + strings.Repeat("x", n) },
		"a zone ending in full stops": func(n int) string { return "fe80::1%x" + strings.Repeat(".", n) },
		"no address before a zone":    func(n int) string { return "fe80::1 1:2:3%x" + strings.Repeat(".", n) },
	} {
		t.Run(name, func(t *testing.T) {
			short, long := tailTime(t, line(12_500)), tailTime(t, line(50_000))
			if long > 8*short {
				t.Errorf("4x the line took %s against %s: %.1fx", long, short, float64(long)/float64(short))
			}
		})
	}
}

// tailTime is the fastest of three redactions of line, checking that each
// redacts something.
func tailTime(t *testing.T, line string) time.Duration {
	t.Helper()
	j := applog.New(nodectl.JournalBytes)
	_, _ = j.Write([]byte(line + "\n"))
	best := time.Duration(math.MaxInt64)
	for range 3 {
		start := time.Now()
		got := nodectl.Tail(j, 0)
		best = min(best, time.Since(start))
		if !strings.Contains(got, "<redacted>") {
			t.Fatal("nothing redacted")
		}
	}
	return best
}
