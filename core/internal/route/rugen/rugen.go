// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Command rugen turns RIPE NCC delegated-extended statistics into the
// list of Russian networks embedded in the "ru" route preset.
//
//	curl -fsSLo ripe.txt https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest
//	go run ./internal/route/rugen -o internal/route/ru_networks.txt ripe.txt
//
// It keeps the RU IPv4 and IPv6 records with status allocated or
// assigned, merges adjacent and overlapping blocks, and writes the
// smallest set of CIDRs covering them, IPv4 first, in address order.
// The same input always yields the same file. With no input path it
// reads standard input.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"go4.org/netipx"
)

const country = "RU"

func main() {
	out := flag.String("o", "", "output file (default standard output)")
	flag.Parse()
	if err := run(flag.Arg(0), *out); err != nil {
		fmt.Fprintln(os.Stderr, "rugen:", err)
		os.Exit(1)
	}
}

func run(inPath, outPath string) error {
	in := io.Reader(os.Stdin)
	if inPath != "" {
		f, err := os.Open(inPath)
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	if outPath == "" {
		return generate(in, os.Stdout)
	}
	var buf strings.Builder
	if err := generate(in, &buf); err != nil {
		return err
	}
	return os.WriteFile(outPath, []byte(buf.String()), 0o644)
}

// generate reads delegated-extended stats from in and writes the
// country's networks to out, one CIDR per line under a header naming
// the stats' end date.
func generate(in io.Reader, out io.Writer) error {
	var (
		set  netipx.IPSetBuilder
		date string
	)
	sc := bufio.NewScanner(in)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "|")
		if date == "" {
			// The version line comes first: version|registry|serial|records|startdate|enddate|UTCoffset.
			if len(f) < 6 {
				return fmt.Errorf("bad version line %q", line)
			}
			date = f[5]
			continue
		}
		if len(f) < 7 || f[1] != country || (f[6] != "allocated" && f[6] != "assigned") {
			continue // summary lines, other countries and statuses, malformed lines
		}
		switch f[2] {
		case "ipv4":
			r, err := v4Range(f[3], f[4])
			if err != nil {
				return fmt.Errorf("%q: %w", line, err)
			}
			set.AddRange(r)
		case "ipv6":
			p, err := v6Prefix(f[3], f[4])
			if err != nil {
				return fmt.Errorf("%q: %w", line, err)
			}
			set.AddPrefix(p)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if date == "" {
		return errors.New("empty input")
	}
	ips, err := set.IPSet()
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	fmt.Fprintf(w, "# %s networks from RIPE NCC delegated-extended stats of %s\n", country, date)
	for _, p := range ips.Prefixes() {
		fmt.Fprintln(w, p)
	}
	return w.Flush()
}

// v4Range is an IPv4 record's block: a start address and a host count,
// which need not be a power of two.
func v4Range(start, count string) (netipx.IPRange, error) {
	a, err := netip.ParseAddr(start)
	if err != nil || !a.Is4() {
		return netipx.IPRange{}, fmt.Errorf("bad IPv4 start %q", start)
	}
	n, err := strconv.ParseUint(count, 10, 32)
	if err != nil || n == 0 {
		return netipx.IPRange{}, fmt.Errorf("bad host count %q", count)
	}
	b := a.As4()
	last := uint64(b[0])<<24 | uint64(b[1])<<16 | uint64(b[2])<<8 | uint64(b[3]) + n - 1
	if last > 0xFFFFFFFF {
		return netipx.IPRange{}, fmt.Errorf("block runs past 255.255.255.255")
	}
	end := netip.AddrFrom4([4]byte{byte(last >> 24), byte(last >> 16), byte(last >> 8), byte(last)})
	return netipx.IPRangeFrom(a, end), nil
}

// v6Prefix is an IPv6 record's block: a start address and a prefix
// length.
func v6Prefix(start, bits string) (netip.Prefix, error) {
	a, err := netip.ParseAddr(start)
	if err != nil || !a.Is6() {
		return netip.Prefix{}, fmt.Errorf("bad IPv6 start %q", start)
	}
	n, err := strconv.Atoi(bits)
	if err != nil || n < 0 || n > 128 {
		return netip.Prefix{}, fmt.Errorf("bad prefix length %q", bits)
	}
	return netip.PrefixFrom(a, n).Masked(), nil
}
