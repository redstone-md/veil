// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
)

// DenyPolicy lists the targets a server refuses to dial, as its
// configuration lists them: deny_domains and deny_cidrs entries,
// presets by name ("preset:ru"). A server advertises it in msg2 so a
// client sends the targets of the presets it knows direct instead of
// into a refusal (docs/PROTOCOL.md §3.7).
type DenyPolicy struct {
	Domains []string
	CIDRs   []string
}

// Empty reports whether the policy lists nothing.
func (p DenyPolicy) Empty() bool { return len(p.Domains) == 0 && len(p.CIDRs) == 0 }

// Noise XK msg2 ("<- e, ee") is the responder's 32-octet ephemeral key
// followed by the payload and its 16-octet AEAD tag.
const msg2Overhead = 32 + 16

// MaxDenyPolicySize is the largest encoded policy body that, behind the
// caps header and its length prefix and before the widest msg2
// padding, still fits one handshake message.
const MaxDenyPolicySize = maxHandshakeMessage - msg2Overhead - 2 - 2 - padMsg2Max

// Check reports whether the policy can be advertised: every entry on
// one line, and the whole within MaxDenyPolicySize.
func (p DenyPolicy) Check() error {
	for _, e := range slices.Concat(p.Domains, p.CIDRs) {
		if strings.ContainsAny(e, "\r\n") {
			return fmt.Errorf("deny entry %q spans lines", e)
		}
	}
	if n := len(p.body()); n > MaxDenyPolicySize {
		return fmt.Errorf("deny policy is %d bytes, more than the %d a handshake can carry: list presets (\"preset:ru\") instead of their entries", n, MaxDenyPolicySize)
	}
	return nil
}

// body is the policy as sent: domain entries one per line, a blank
// line, network entries one per line. Blank entries are dropped.
func (p DenyPolicy) body() string {
	return strings.Join(nonBlank(p.Domains), "\n") + "\n\n" + strings.Join(nonBlank(p.CIDRs), "\n")
}

// appendDenyPolicy appends the policy section: a u16 big-endian body
// length, then the body.
func appendDenyPolicy(b []byte, p DenyPolicy) []byte {
	body := p.body()
	b = binary.BigEndian.AppendUint16(b, uint16(len(body)))
	return append(b, body...)
}

// parseDenyPolicy reads the policy section at the start of b. A section
// that overruns b or lacks the blank separator parses as no policy:
// the exit still refuses what it denies.
func parseDenyPolicy(b []byte) DenyPolicy {
	if len(b) < 2 {
		return DenyPolicy{}
	}
	n := int(binary.BigEndian.Uint16(b))
	if len(b)-2 < n {
		return DenyPolicy{}
	}
	domains, cidrs, ok := strings.Cut(string(b[2:2+n]), "\n\n")
	if !ok {
		return DenyPolicy{}
	}
	return DenyPolicy{Domains: lines(domains), CIDRs: lines(cidrs)}
}

// lines splits s into its non-empty lines; nil when there are none.
func lines(s string) []string {
	return nonBlank(strings.Split(s, "\n"))
}

// nonBlank returns the entries that are not blank; nil when none are.
func nonBlank(entries []string) []string {
	var out []string
	for _, e := range entries {
		if strings.TrimSpace(e) != "" {
			out = append(out, e)
		}
	}
	return out
}
