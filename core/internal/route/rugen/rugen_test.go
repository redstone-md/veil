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

const stats = `2|ripencc|1796252399|12|19700101|20261202|+0100
ripencc|*|ipv4|*|8|summary
ripencc|*|ipv6|*|2|summary
# a comment
ripencc|RU|ipv4|10.0.1.0|256|20100101|allocated|a
ripencc|RU|ipv4|10.0.0.0|256|20100101|assigned|b
ripencc|RU|ipv4|10.0.0.128|64|20100101|allocated|c
ripencc|RU|ipv4|192.0.2.0|768|20100101|allocated|d
ripencc|DE|ipv4|10.0.2.0|256|20100101|allocated|e
ripencc|RU|ipv4|10.0.3.0|256|20100101|reserved|f
ripencc||ipv4|10.0.4.0|256|20100101|available|g
ripencc|RU|asn|1234|1|20100101|allocated|h
ripencc|RU|ipv4|255.255.255.0|256|20100101|allocated|i
ripencc|RU|ipv6|2a02:6b9::|32|20100101|allocated|j
ripencc|RU|ipv6|2a02:6b8::|32|20100101|assigned|k
`

const want = `# RU networks from RIPE NCC delegated-extended stats of 20261202
10.0.0.0/23
192.0.2.0/23
192.0.4.0/24
255.255.255.0/24
2a02:6b8::/31
`

func TestGenerate(t *testing.T) {
	if got := gen(t, stats); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestGenerateIgnoresRecordOrder(t *testing.T) {
	lines := strings.SplitAfter(stats, "\n")
	slices.Reverse(lines[1:]) // the version line stays first
	if got := gen(t, strings.Join(lines, "")); got != want {
		t.Errorf("reordered input changed the output:\n%s", got)
	}
}

func TestGenerateRejectsBadRecords(t *testing.T) {
	for _, rec := range []string{
		"ripencc|RU|ipv4|10.0.0.300|256|20100101|allocated|x",
		"ripencc|RU|ipv4|10.0.0.0|0|20100101|allocated|x",
		"ripencc|RU|ipv4|255.255.255.0|512|20100101|allocated|x",
		"ripencc|RU|ipv6|2a02:6b8::|129|20100101|allocated|x",
		"ripencc|RU|ipv6|10.0.0.0|8|20100101|allocated|x",
	} {
		var out strings.Builder
		in := "2|ripencc|1|1|19700101|20261202|+0100\n" + rec + "\n"
		if err := generate(strings.NewReader(in), &out); err == nil {
			t.Errorf("%s: accepted", rec)
		}
	}
}

func gen(t *testing.T, in string) string {
	t.Helper()
	var out strings.Builder
	if err := generate(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}
