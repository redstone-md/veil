// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package forward

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/redstone-md/veil/core/internal/route"
)

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"8.8.8.8": true, "77.88.8.8": true, "2a00:1450:4001::1": true,
		"127.0.0.1": false, "10.1.2.3": false, "192.168.1.1": false, "172.16.0.1": false,
		"169.254.169.254": false, "100.64.0.1": false, "0.0.0.0": false, "::1": false,
		"fe80::1": false, "fd00::1": false, "224.0.0.1": false, "::ffff:127.0.0.1": false,
		"0.1.2.3": false, "192.0.0.8": false, "198.18.0.1": false, "240.0.0.1": false, "255.255.255.255": false,
		// IPv6 addresses that carry an IPv4 one: NAT64 is as public as the
		// address it reaches; 6to4, Teredo, local NAT64 and IPv4-compatible
		// addresses are refused whatever they carry.
		"64:ff9b::808:808": true, "64:ff9b::a00:1": false, "64:ff9b::7f00:1": false,
		"64:ff9b:1::a00:1": false, "2002:7f00:1::1": false, "2002:808:808::1": false,
		"2001:0:4136:e378:8000:63bf:3fff:fdd2": false, "::a00:1": false, "::808:808": false,
	} {
		if got := IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: got %v want %v", addr, got, want)
		}
	}
}

// TestDialGuard: the private-address check works as before, alone and
// next to a deny list, and the deny list applies with private targets
// allowed.
func TestDialGuard(t *testing.T) {
	deny, err := route.New(nil, []string{"203.0.113.0/24", "127.0.0.1"})
	if err != nil {
		t.Fatal(err)
	}
	if dialGuard(nil, nil) != nil {
		t.Error("guard installed with nothing to check")
	}
	denied := func(rule string) func(error) bool {
		return func(err error) bool {
			d, ok := errors.AsType[*deniedError](err)
			return ok && d.rule == rule
		}
	}
	nonPublic := func(err error) bool { return errors.Is(err, ErrNonPublic) }
	passes := func(err error) bool { return err == nil }
	for _, tc := range []struct {
		refuse  error
		deny    *route.Rules
		address string
		want    func(error) bool
	}{
		{errPrivateTarget, nil, "127.0.0.1:22", nonPublic},
		{errPrivateTarget, nil, "1.1.1.1:443", passes},
		{errPrivateTarget, deny, "10.0.0.1:22", nonPublic},
		{errPrivateTarget, deny, "203.0.113.9:443", denied("203.0.113.0/24")},
		{errPrivateTarget, deny, "1.1.1.1:443", passes},
		{nil, deny, "127.0.0.1:22", denied("127.0.0.1/32")},
		{nil, deny, "127.0.0.2:22", passes},
		{nil, deny, "[::ffff:203.0.113.9]:443", denied("203.0.113.0/24")},
	} {
		if err := dialGuard(tc.refuse, tc.deny)("tcp", tc.address, nil); !tc.want(err) {
			t.Errorf("refuse=%v deny=%v %s: err %v", tc.refuse, tc.deny != nil, tc.address, err)
		}
	}
}

// A client's dial to a non-public address names the setting that allows
// it; PublicOnly, which webhooks and Reality splices dial through and
// which no setting relaxes, does not.
func TestNonPublicRefusalNamesItsSetting(t *testing.T) {
	addr := "[2002:7f00:1::1]:22" // 6to4 carrying 127.0.0.1
	client := dialGuard(errPrivateTarget, nil)("tcp", addr, nil)
	if !errors.Is(client, ErrNonPublic) || !strings.Contains(client.Error(), "allow_private_targets") {
		t.Errorf("client egress: %v, want ErrNonPublic naming allow_private_targets", client)
	}
	if err := PublicOnly("tcp", addr, nil); !errors.Is(err, ErrNonPublic) || strings.Contains(err.Error(), "allow_private_targets") {
		t.Errorf("PublicOnly: %v, want ErrNonPublic alone", err)
	}
}
