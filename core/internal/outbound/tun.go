// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package outbound

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/frame"
)

// sniffTimeout bounds how long a TUN flow waits for its client's first
// bytes before it is routed by address. A client that speaks first
// sends them right after the TCP handshake, which the in-process
// netstack completes locally, so they arrive in well under a
// millisecond; only server-speaks-first protocols off the ports
// serverFirst knows (MySQL, SSH servers that wait) pay the full
// timeout, once per connection. 300 ms is sing-box's default sniff
// timeout, which makes the same trade.
const sniffTimeout = 300 * time.Millisecond

// serverFirst reports whether port is the well-known port of a
// plaintext protocol whose client waits for the server's greeting
// (FTP, SMTP, submission, POP3, IMAP): its first bytes will not come,
// so waiting for them would only delay the flow. sing-box skips the
// same ports.
func serverFirst(port uint16) bool {
	switch port {
	case 21, 25, 587, 110, 143:
		return true
	}
	return false
}

// TunnelFunc opens the tunnel side of a flow.
type TunnelFunc func(ctx context.Context) (net.Conn, error)

// DialTUN opens a TCP flow lifted off a TUN device, where only the
// destination address is known. A destination in a direct network is
// dialed direct at once. Otherwise, when the rules (local or required
// by the server) name domains and the
// port is not a server-speaks-first one, the flow waits for the
// client's first bytes and goes direct when the TLS SNI or HTTP Host
// they carry matches; anything else, including bytes that never come,
// takes the tunnel. The direct dial always targets dst: the name only
// decides the route. A direct dial the platform cannot keep out of its
// VPN (ErrNoBypass) takes the tunnel instead.
//
// The returned conn holds the first bytes until the route is chosen and
// passes them on intact; a dial that fails by then surfaces as the
// error of the conn's Read and Write. ctx must outlive the decision.
func (r *Router) DialTUN(ctx context.Context, dst netip.AddrPort, tunnel TunnelFunc) (net.Conn, error) {
	target := frame.Address{IP: dst.Addr().AsSlice(), Port: dst.Port()}
	if r.Route(target).Direct {
		return r.dialDirectOr(ctx, target, tunnel)
	}
	if r == nil || !(r.rules.HasDomains() || r.required.Load().HasDomains()) || serverFirst(dst.Port()) {
		return tunnel(ctx)
	}
	f := &firstBytesConn{
		remote: net.TCPAddrFromAddrPort(dst),
		ready:  make(chan struct{}),
		open: func(name string) (net.Conn, error) {
			if name != "" && r.Route(frame.Address{Host: name}).Direct {
				return r.dialDirectOr(ctx, target, tunnel)
			}
			return tunnel(ctx)
		},
	}
	// Set the timer under mu, which its callback takes first.
	f.mu.Lock()
	f.timer = time.AfterFunc(sniffTimeout, f.decide)
	f.mu.Unlock()
	return f, nil
}

// dialDirectOr dials target direct over TCP, or through tunnel when the
// direct socket cannot bypass the VPN.
func (r *Router) dialDirectOr(ctx context.Context, target frame.Address, tunnel TunnelFunc) (net.Conn, error) {
	c, err := r.Dial(ctx, "tcp", target)
	if errors.Is(err, ErrNoBypass) {
		return tunnel(ctx)
	}
	return c, err
}

// firstBytesConn is a flow whose route waits on its first bytes. Writes
// are buffered until they name the server, prove they cannot, or the
// timer fires; then the route is dialed and the buffer flushed. Reads
// wait for that decision.
type firstBytesConn struct {
	open   func(name string) (net.Conn, error)
	remote net.Addr
	timer  *time.Timer
	ready  chan struct{} // closed once conn or err is set

	mu   sync.Mutex // guards buf, conn and err until ready is closed
	buf  []byte
	conn net.Conn
	err  error
}

// result reports the decided connection, if the route is chosen.
func (f *firstBytesConn) result() (net.Conn, error, bool) {
	select {
	case <-f.ready:
		return f.conn, f.err, true
	default:
		return nil, nil, false
	}
}

func (f *firstBytesConn) Write(p []byte) (int, error) {
	if c, err, ok := f.result(); ok {
		if err != nil {
			return 0, err
		}
		return c.Write(p)
	}
	f.mu.Lock()
	if f.isDecided() {
		f.mu.Unlock()
		return f.Write(p)
	}
	f.buf = append(f.buf, p...)
	name, res := sniff(f.buf)
	if res == needMore && len(f.buf) < maxSniff {
		f.mu.Unlock()
		return len(p), nil
	}
	f.decideLocked(name)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// isDecided reports whether ready is closed; callers hold mu.
func (f *firstBytesConn) isDecided() bool {
	_, _, ok := f.result()
	return ok
}

// decide routes the flow by what has arrived so far: called by the
// timer, and by a caller that stops waiting (half-close, deadlines).
func (f *firstBytesConn) decide() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isDecided() {
		return
	}
	name, _ := sniff(f.buf)
	f.decideLocked(name)
}

// decideLocked dials the route for name and flushes the buffered
// bytes. Callers hold mu and have checked the flow is undecided.
func (f *firstBytesConn) decideLocked(name string) {
	f.timer.Stop()
	conn, err := f.open(name)
	if err == nil && len(f.buf) > 0 {
		if _, err = conn.Write(f.buf); err != nil {
			err = errors.Join(err, conn.Close())
		}
	}
	f.buf = nil
	if err != nil {
		f.err = err
	} else {
		f.conn = conn
	}
	close(f.ready)
}

// decided routes the flow now if it is still waiting, and returns the
// chosen connection.
func (f *firstBytesConn) decided() (net.Conn, error) {
	f.decide()
	return f.conn, f.err
}

func (f *firstBytesConn) Read(p []byte) (int, error) {
	<-f.ready
	if f.err != nil {
		return 0, f.err
	}
	return f.conn.Read(p)
}

// Close ends the flow; one still waiting for first bytes is never
// dialed.
func (f *firstBytesConn) Close() error {
	f.mu.Lock()
	if !f.isDecided() {
		f.timer.Stop()
		f.err = net.ErrClosed
		close(f.ready)
	}
	f.mu.Unlock()
	if f.conn != nil {
		return f.conn.Close()
	}
	return nil
}

// CloseWrite half-closes the flow, routing it first if the client
// closed before its first bytes named a server.
func (f *firstBytesConn) CloseWrite() error {
	c, err := f.decided()
	if err != nil {
		return err
	}
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// LocalAddr is unknown until the route is chosen.
func (f *firstBytesConn) LocalAddr() net.Addr {
	if c, err, ok := f.result(); ok && err == nil {
		return c.LocalAddr()
	}
	return &net.TCPAddr{}
}

func (f *firstBytesConn) RemoteAddr() net.Addr { return f.remote }

// The deadline setters route the flow first: a caller setting one has
// stopped waiting for more first bytes.

func (f *firstBytesConn) SetDeadline(t time.Time) error {
	return f.withConn(func(c net.Conn) error { return c.SetDeadline(t) })
}

func (f *firstBytesConn) SetReadDeadline(t time.Time) error {
	return f.withConn(func(c net.Conn) error { return c.SetReadDeadline(t) })
}

func (f *firstBytesConn) SetWriteDeadline(t time.Time) error {
	return f.withConn(func(c net.Conn) error { return c.SetWriteDeadline(t) })
}

func (f *firstBytesConn) withConn(do func(net.Conn) error) error {
	c, err := f.decided()
	if err != nil {
		return err
	}
	return do(c)
}
