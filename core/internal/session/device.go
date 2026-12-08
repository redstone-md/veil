// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxDeviceName is the longest device name carried in the handshake, in
// bytes.
const maxDeviceName = 64

// Device identifies the client device in handshake message 3, so a server
// can count and name the devices behind one user key.
type Device struct {
	ID   [deviceIDLen]byte
	Name string
}

// deviceIDLen is the length of a device ID; the section's name length byte
// follows it.
const deviceIDLen = 16

// HexID is the device's ID as nodes and the panel write it: the lowercase
// hex of its 16 bytes, or "" for no device (a nil d).
func (d *Device) HexID() string {
	if d == nil {
		return ""
	}
	return hex.EncodeToString(d.ID[:])
}

// DeviceID derives a device ID from a platform-provided identifier and the
// user's public key. Mixing in the key makes the ID differ per user, so two
// users sharing a device are not linkable by it.
func DeviceID(platformID string, userPub []byte) [deviceIDLen]byte {
	h := sha256.New()
	h.Write([]byte("veil-device-v1"))
	h.Write([]byte(platformID))
	h.Write(userPub)
	return [deviceIDLen]byte(h.Sum(nil))
}

// appendDevice appends the device section (docs/PROTOCOL.md §3.7):
// ID ‖ u8 name length ‖ name, with the name cut to maxDeviceName bytes on a
// rune boundary.
func appendDevice(b []byte, d Device) []byte {
	name := d.Name
	if len(name) > maxDeviceName {
		cut := maxDeviceName
		for cut > 0 && !utf8.RuneStart(name[cut]) {
			cut--
		}
		name = name[:cut]
	}
	b = append(b, d.ID[:]...)
	b = append(b, byte(len(name)))
	return append(b, name...)
}

// parseDevice reads a device section from the start of b. A section that
// overruns b yields nil: the payload is advisory, so it is no error.
func parseDevice(b []byte) *Device {
	if len(b) <= deviceIDLen {
		return nil
	}
	n := min(int(b[deviceIDLen]), maxDeviceName)
	start := deviceIDLen + 1
	if len(b) < start+n {
		return nil
	}
	// The name reaches the panel UI and logs: drop invalid UTF-8 and
	// control characters.
	name := strings.ToValidUTF8(string(b[start:start+n]), "")
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	d := &Device{Name: name}
	copy(d.ID[:], b[:deviceIDLen])
	return d
}
