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

// rawMsg3Initiator is an initiator whose msg3 payload is chosen by the test.
func rawMsg3Initiator(c *tconn, kp crypto.Keypair, remote, payload []byte) (*Established, error) {
	hs, err := crypto.NewHandshake(crypto.HandshakeConfig{Role: crypto.RoleInitiator, LocalStatic: kp, RemoteStatic: remote})
	if err != nil {
		return nil, err
	}
	steps := func() (msg []byte, err error) {
		if msg, _, _, err = hs.WriteMessage(nil, nil); err != nil {
			return nil, err
		}
		if err = writeFramed(c, msg); err != nil {
			return nil, err
		}
		if msg, err = readFramed(c); err != nil {
			return nil, err
		}
		_, _, _, err = hs.ReadMessage(nil, msg)
		return nil, err
	}
	if _, err := steps(); err != nil {
		return nil, err
	}
	msg, send, recv, err := hs.WriteMessage(nil, payload)
	if err != nil {
		return nil, err
	}
	if err := writeFramed(c, msg); err != nil {
		return nil, err
	}
	return &Established{Send: send, Recv: recv}, nil
}

func TestMalformedDeviceSectionIsIgnored(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	for name, section := range map[string][]byte{
		"empty":    nil,
		"short-id": make([]byte, 5),
		"overrun":  append(make([]byte, deviceIDLen), 40, 'a', 'b'),
	} {
		t.Run(name, func(t *testing.T) {
			payload := append([]byte{capsVersion, capDevice}, section...)
			_, s := handshakeBoth(t,
				func(c *tconn) (*Established, error) { return rawMsg3Initiator(c, *cliKP, srvKP.Public, payload) },
				func(c *tconn) (*Established, error) { return HandshakeAsResponder(c, *srvKP, DenyPolicy{}) },
			)
			if s.Device != nil {
				t.Fatalf("device %+v from a malformed section", s.Device)
			}
		})
	}
}

func TestInvalidUTF8NameIsSanitized(t *testing.T) {
	for name, raw := range map[string]string{
		"invalid-utf8": "a\xffb\xfe",
		"control":      "a\n\x1bb",
	} {
		t.Run(name, func(t *testing.T) {
			section := append(append(make([]byte, deviceIDLen), byte(len(raw))), raw...)
			d := parseDevice(section)
			if d == nil || d.Name != "ab" {
				t.Fatalf("got %+v, want name %q", d, "ab")
			}
		})
	}
}

func TestDeviceInitiatorAgainstLegacyResponder(t *testing.T) {
	srvKP, _ := crypto.GenerateKeypair()
	cliKP, _ := crypto.GenerateKeypair()
	dev := &Device{Name: "Pixel 9"}
	c, _ := handshakeBoth(t,
		func(c *tconn) (*Established, error) { return HandshakeAsInitiator(c, *cliKP, srvKP.Public, dev) },
		func(c *tconn) (*Established, error) { return legacyResponder(c, *srvKP) },
	)
	if c.Send == nil {
		t.Fatal("no session")
	}
}

func TestDeviceHexID(t *testing.T) {
	var none *Device
	if none.HexID() != "" {
		t.Fatal("no device must have no ID")
	}
	d := &Device{}
	d.ID[0] = 0xab
	if got := d.HexID(); got != "ab"+strings.Repeat("0", 30) {
		t.Fatalf("HexID = %q", got)
	}
}
