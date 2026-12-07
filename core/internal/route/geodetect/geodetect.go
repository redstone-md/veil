// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Command geodetect turns the v2fly domain-list-community category
// "category-ip-geo-detect" into the list of IP-check, geo-IP and
// VPN-detection domains embedded in the "ru" route preset. These sites
// judge a visitor by the address they see, so they must be reached
// from the client's own Russian address, not through the tunnel.
//
//	D=https://raw.githubusercontent.com/v2fly/domain-list-community/master/data
//	curl -fsSLo /tmp/geo/category-ip-geo-detect $D/category-ip-geo-detect
//	curl -fsSLo /tmp/geo/ipip $D/ipip
//	curl -fsSLo /tmp/geo/test-ipv6 $D/test-ipv6
//	go run ./internal/route/geodetect -o internal/route/ru_ipcheck.txt /tmp/geo/*
//
// Pass the category file and every file it "include:"s. Each input is
// read as a v2fly list: "domain:" and "full:" prefixes and "@attr"
// attributes are stripped, and "include:", "keyword:" and "regexp:"
// lines are dropped. Domains in the exclude list below are removed.
// The output is sorted and unique, under a header naming the source,
// its licence and the date of the run.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

// exclude lists category entries that are general network tools or
// unrelated sites rather than IP-echo, geo-IP or VPN-detection
// services. They stay on the tunnel.
var exclude = []string{
	// Network lookup and diagnostic tools.
	"bgp.he.net", "bgp.tools", "httpbin.org", "hackertarget.com",
	"check-host.cc", "check-host.cn", "check-host.eu", "check-host.net",
	"whoisxmlapi.com", "osint.sh", "ugtop.com", "webbrowsertools.com",
	// Link and IP loggers: tracking tools, not services that report the visitor's IP.
	"grabify.link", "grabify.org", "iplogger.com", "iplogger.info",
	"iplogger.org", "iplogger.ru", "iplogger.site",
	// Vendors and reviewers that are not detection services themselves.
	"vpnmentor.com", "iproyal.com", "51degrees.com", "flagfox.net",
}

func main() {
	out := flag.String("o", "", "output file (default standard output)")
	flag.Parse()
	if err := run(flag.Args(), *out); err != nil {
		fmt.Fprintln(os.Stderr, "geodetect:", err)
		os.Exit(1)
	}
}

func run(inPaths []string, outPath string) error {
	if len(inPaths) == 0 {
		return fmt.Errorf("no input files")
	}
	var domains []string
	for _, p := range inPaths {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		domains = append(domains, parse(f)...)
		f.Close()
	}
	domains = slices.DeleteFunc(domains, func(d string) bool { return slices.Contains(exclude, d) })
	slices.Sort(domains)
	domains = slices.Compact(domains)

	var buf strings.Builder
	fmt.Fprintf(&buf, "# IP-check, geo-IP and VPN-detection domains from v2fly/domain-list-community category-ip-geo-detect (MIT), %s\n",
		time.Now().UTC().Format("2006-01-02"))
	for _, d := range domains {
		buf.WriteString(d + "\n")
	}
	if outPath == "" {
		_, err := io.WriteString(os.Stdout, buf.String())
		return err
	}
	return os.WriteFile(outPath, []byte(buf.String()), 0o644)
}

// parse returns the domains of a v2fly list in file order: "domain:"
// and "full:" prefixes and "@attr" attributes are stripped, and blank,
// comment, "include:", "keyword:" and "regexp:" lines are dropped.
func parse(r io.Reader) []string {
	var out []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		fields := strings.Fields(line) // fields[1:] are attributes
		if len(fields) == 0 {
			continue
		}
		d := fields[0]
		switch {
		case strings.HasPrefix(d, "include:"), strings.HasPrefix(d, "keyword:"), strings.HasPrefix(d, "regexp:"):
			continue
		}
		d = strings.TrimPrefix(strings.TrimPrefix(d, "domain:"), "full:")
		out = append(out, strings.ToLower(d))
	}
	return out
}
