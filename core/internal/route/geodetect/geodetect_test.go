// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package main

import (
	"slices"
	"strings"
	"testing"
)

func TestParseV2flyList(t *testing.T) {
	in := "domain:a.com\nfull:b.c.com\nc.org\ninclude:ipip\nkeyword:x\nregexp:.*\n# comment\nd.net @cn\n\n"
	want := []string{"a.com", "b.c.com", "c.org", "d.net"}
	if got := parse(strings.NewReader(in)); !slices.Equal(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}
