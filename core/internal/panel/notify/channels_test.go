package notify

import (
	"errors"
	"testing"
)

// A webhook URL naming an IPv6 address that carries a private IPv4 one is
// as private as that address, unless the channel may reach private
// networks.
func TestCheckURLLooksThroughIPv4InIPv6(t *testing.T) {
	for _, host := range []string{"[2002:a00:1::1]", "[64:ff9b::a00:1]", "[2001:0:4136:e378:8000:63bf:3fff:fdd2]", "[::a00:1]"} {
		if err := CheckURL("https://"+host+"/hook", false); !errors.Is(err, ErrPrivateURL) {
			t.Errorf("%s: %v, want ErrPrivateURL", host, err)
		}
		if err := CheckURL("https://"+host+"/hook", true); err != nil {
			t.Errorf("%s with private networks allowed: %v", host, err)
		}
	}
	if err := CheckURL("https://[64:ff9b::808:808]/hook", false); err != nil {
		t.Errorf("NAT64 to a public address: %v", err)
	}
}
