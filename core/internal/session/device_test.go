// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/redstone-md/veil/core/internal/crypto"
)

// deviceHandshake runs a handshake where the initiator announces dev and
// returns what the responder learned.
func deviceHandshake(t *testing.T, dev *Device) *Device {
	t.Helper()
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	_, s := handshakeBoth(t,
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public, dev) },
		func(c *tconn) (*Established, error) { return HandshakeAsResponder(c, *srvKP, DenyPolicy{}) },
	)
	return s.Device
}

func TestDeviceTravelsInMsg3(t *testing.T) {
	want := Device{ID: [16]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, Name: "Pixel 9"}
	got := deviceHandshake(t, &want)
	if got == nil || *got != want {
		t.Fatalf("responder saw %+v, want %+v", got, want)
	}
}

func TestNoDeviceIsNil(t *testing.T) {
	if got := deviceHandshake(t, nil); got != nil {
		t.Fatalf("responder saw %+v, want nil", got)
	}
}

func TestLongNameIsTruncatedTo64Bytes(t *testing.T) {
	name := strings.Repeat("€", 30) // 90 bytes, 3 per rune: byte 64 falls mid-rune
	got := deviceHandshake(t, &Device{Name: name})
	if got == nil {
		t.Fatal("device lost")
	}
	if len(got.Name) > 64 || !utf8.ValidString(got.Name) || !strings.HasPrefix(name, got.Name) {
		t.Fatalf("name %q (%d bytes) is not a UTF-8 prefix of at most 64 bytes", got.Name, len(got.Name))
	}
	if len(got.Name) != 63 {
		t.Fatalf("name is %d bytes, want 63 (21 whole runes)", len(got.Name))
	}
}

func TestDeviceIDDependsOnUser(t *testing.T) {
	a := DeviceID("android-id-1", []byte("user-a"))
	b := DeviceID("android-id-1", []byte("user-b"))
	if a == b {
		t.Fatal("two users on one device share an ID")
	}
	if a != DeviceID("android-id-1", []byte("user-a")) {
		t.Fatal("ID is not stable")
	}
}
