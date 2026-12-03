// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"golang.org/x/net/http2"
)

// ErrSpoofed reports that the TLS handshake was answered by something
// other than our server — typically a DPI middlebox relaying the
// connection to the real site whose SNI we used. The connection has
// been spent on a browser-like page fetch and closed.
var ErrSpoofed = errors.New("realitytr: server certificate is not ours — handshake intercepted or relayed (active probing?)")

// browseLikeAClient performs one ordinary GET / over an established
// TLS connection, speaking h2 or HTTP/1.1 per the negotiated ALPN,
// reads (part of) the response and returns. This is what a browser
// with this ClientHello would do, so an observer that relayed us to
// the real site sees a normal page view rather than binary noise.
func browseLikeAClient(c interface {
	net.Conn
	ConnectionStateALPN() string
}, host string) {
	_ = c.SetDeadline(time.Now().Add(8 * time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/", nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")

	var resp *http.Response
	if c.ConnectionStateALPN() == "h2" {
		// The net/http replacement dials its own connection; this page
		// view must ride the uTLS connection we already hold.
		cc, err := (&http2.Transport{}).NewClientConn(c) //nolint:staticcheck // SA1019, see above
		if err != nil {
			return
		}
		defer func() { _ = cc.Close() }()
		resp, err = cc.RoundTrip(req)
		if err != nil {
			return
		}
	} else {
		if err := req.Write(c); err != nil {
			return
		}
		resp, err = http.ReadResponse(bufio.NewReader(c), req)
		if err != nil {
			return
		}
	}
	_, _ = io.CopyN(io.Discard, resp.Body, 256*1024)
	_ = resp.Body.Close()
}
