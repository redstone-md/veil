// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package outbound

import (
	"bufio"
	"bytes"
	"net/http"
	"net/url"

	"golang.org/x/crypto/cryptobyte"
)

// maxSniff caps how many first bytes a flow buffers while its name is
// read: one full TLS record (16 KiB plus the 5-byte header), which also
// holds any sane set of HTTP/1 request headers.
const maxSniff = 5 + 16384

// sniffResult is what the first bytes of a flow say about its name.
type sniffResult int

const (
	needMore sniffResult = iota // a prefix of something that may carry a name
	noName                      // no name can be read from these bytes
	named                       // name holds the server name
)

// sniff reads the server name a client put in its first bytes: the SNI
// of a TLS ClientHello or the Host of an HTTP/1 request. Anything it
// cannot parse is noName, so the flow is routed by address.
func sniff(b []byte) (string, sniffResult) {
	if len(b) == 0 {
		return "", needMore
	}
	if b[0] == 0x16 { // TLS handshake record
		return sniffTLS(b)
	}
	return sniffHTTP(b)
}

// sniffTLS reads the SNI from a ClientHello that fits in the first
// record. A hello fragmented over several records is noName.
func sniffTLS(b []byte) (string, sniffResult) {
	if len(b) < 5 {
		return "", needMore
	}
	rec := cryptobyte.String(b[1:])
	var version uint16
	var body cryptobyte.String
	if !rec.ReadUint16(&version) || version>>8 != 3 {
		return "", noName
	}
	if !rec.ReadUint16LengthPrefixed(&body) {
		return "", needMore // the record is still arriving
	}
	var msgType uint8
	var hello cryptobyte.String
	if !body.ReadUint8(&msgType) || msgType != 1 || !body.ReadUint24LengthPrefixed(&hello) {
		return "", noName
	}
	var sessionID, suites, compression, exts cryptobyte.String
	if !hello.Skip(2+32) || // legacy_version, random
		!hello.ReadUint8LengthPrefixed(&sessionID) ||
		!hello.ReadUint16LengthPrefixed(&suites) ||
		!hello.ReadUint8LengthPrefixed(&compression) ||
		!hello.ReadUint16LengthPrefixed(&exts) {
		return "", noName
	}
	for !exts.Empty() {
		var typ uint16
		var ext cryptobyte.String
		if !exts.ReadUint16(&typ) || !exts.ReadUint16LengthPrefixed(&ext) {
			return "", noName
		}
		if typ == 0 { // server_name
			return serverName(ext)
		}
	}
	return "", noName
}

// serverName reads the host_name entry of a server_name extension
// (RFC 6066 §3).
func serverName(ext cryptobyte.String) (string, sniffResult) {
	var list cryptobyte.String
	if !ext.ReadUint16LengthPrefixed(&list) {
		return "", noName
	}
	for !list.Empty() {
		var kind uint8
		var name cryptobyte.String
		if !list.ReadUint8(&kind) || !list.ReadUint16LengthPrefixed(&name) {
			return "", noName
		}
		if kind == 0 && len(name) > 0 {
			return string(name), named
		}
	}
	return "", noName
}

// httpMethods are the request methods whose flows are read for a Host.
var httpMethods = [][]byte{
	[]byte("GET "), []byte("POST "), []byte("HEAD "), []byte("PUT "),
	[]byte("DELETE "), []byte("OPTIONS "), []byte("PATCH "), []byte("CONNECT "),
}

// sniffHTTP reads the Host of an HTTP/1 request once its headers are
// complete.
func sniffHTTP(b []byte) (string, sniffResult) {
	started := false
	for _, m := range httpMethods {
		n := min(len(b), len(m))
		if bytes.Equal(b[:n], m[:n]) {
			started = true
			break
		}
	}
	if !started {
		return "", noName
	}
	if !bytes.Contains(b, []byte("\r\n\r\n")) {
		return "", needMore
	}
	req, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(b)))
	if err != nil {
		return "", noName
	}
	if host := (&url.URL{Host: req.Host}).Hostname(); host != "" {
		return host, named
	}
	return "", noName
}
