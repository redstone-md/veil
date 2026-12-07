package panelsync

import (
	"strings"
	"testing"
)

func TestJoinTokenRoundTrip(t *testing.T) {
	for _, in := range []JoinToken{
		{URL: "https://panel.example:8443", PinSHA256: "ab12", Secret: "s3cret"},
		{URL: "https://panel.example", Secret: "s3cret"},
	} {
		got, err := DecodeJoinToken(in.Encode())
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got != in {
			t.Fatalf("got %+v, want %+v", got, in)
		}
	}
}

func TestDecodeJoinTokenRejectsGarbage(t *testing.T) {
	valid := JoinToken{URL: "https://p", Secret: "s"}.Encode()
	for name, s := range map[string]string{
		"missing prefix": strings.TrimPrefix(valid, tokenPrefix),
		"bad base64":     tokenPrefix + "!!!not-base64!!!",
		"bad json":       JoinToken{}.Encode()[:len(tokenPrefix)] + "bm90anNvbg",
		"empty url":      JoinToken{Secret: "s"}.Encode(),
		"empty secret":   JoinToken{URL: "https://p"}.Encode(),
	} {
		if _, err := DecodeJoinToken(s); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
