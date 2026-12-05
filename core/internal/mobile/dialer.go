// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/session"
)

// sessionDialer is a tun2socks proxy.Dialer that opens Veil streams
// on the client's live session directly, instead of looping every
// TUN flow through the local SOCKS5 listener. That removes, per flow,
// a loopback TCP connection (two extra sockets, a SOCKS negotiation
// round trip) and, per byte, two extra copies and four syscalls.
//
// Every flow goes through router (outbound.Router.DialTUN): those the
// client's direct rules, or the rules its server requires, match bypass
// the session.
type sessionDialer struct {
	cli *client.Client
	// router returns the router deciding the flows; nil (the client is
	// not running yet) sends them all through the tunnel.
	router func() *outbound.Router
}

// newSessionDialer returns the dialer of a pipe serving cli, routed by
// cli's router (built once cli runs). cli's direct dial must not
// re-enter the pipe's own TUN.
func newSessionDialer(cli *client.Client) *sessionDialer {
	return &sessionDialer{cli: cli, router: cli.Router}
}

// sessionWait bounds how long a new flow waits for a session during
// a reconnect before failing (tun2socks then RSTs the app's flow).
const sessionWait = 5 * time.Second

func (d *sessionDialer) session(ctx context.Context) (*session.Session, error) {
	wctx, cancel := context.WithTimeout(ctx, sessionWait)
	defer cancel()
	return d.cli.WaitSession(wctx)
}

func target(m *M.Metadata) frame.Address {
	ip := m.DstIP.Unmap()
	return frame.Address{IP: net.IP(ip.AsSlice()), Port: m.DstPort}
}

// DialContext implements proxy.Dialer for TCP flows.
func (d *sessionDialer) DialContext(ctx context.Context, m *M.Metadata) (net.Conn, error) {
	return d.router().DialTUN(ctx, netip.AddrPortFrom(m.DstIP.Unmap(), m.DstPort), func(ctx context.Context) (net.Conn, error) {
		return d.dialStream(ctx, m)
	})
}

// dialStream opens the tunnel side of a TCP flow.
func (d *sessionDialer) dialStream(ctx context.Context, m *M.Metadata) (net.Conn, error) {
	sess, err := d.session(ctx)
	if err != nil {
		return nil, err
	}
	st, err := sess.OpenStream(ctx, target(m))
	if err != nil {
		return nil, err
	}
	return &streamConn{Stream: st, cli: d.cli, remote: m.TCPAddr()}, nil
}

// DialUDP implements proxy.Dialer for UDP flows: a direct socket when
// the destination address matches the direct rules (UDP is routed by
// address only), else one Datagram stream per flow. A direct socket
// that cannot bypass the VPN sends the flow through the tunnel too.
// tun2socks wraps the result in a symmetric-NAT filter, so a flow only
// ever talks to its original destination.
func (d *sessionDialer) DialUDP(m *M.Metadata) (net.PacketConn, error) {
	ctx := context.Background()
	if r := d.router(); r.Route(target(m)).Direct {
		return outbound.DialDirectOr(ctx, r, "udp", target(m), func(c net.Conn) net.PacketConn {
			return &connectedPacketConn{Conn: c, remote: m.UDPAddr()}
		}, func(ctx context.Context) (net.PacketConn, error) { return d.dialDatagram(ctx, m) })
	}
	return d.dialDatagram(ctx, m)
}

// dialDatagram opens the tunnel side of a UDP flow: a Datagram stream.
func (d *sessionDialer) dialDatagram(ctx context.Context, m *M.Metadata) (net.PacketConn, error) {
	sess, err := d.session(ctx)
	if err != nil {
		return nil, err
	}
	st, err := sess.OpenStreamWithType(ctx, target(m), frame.StreamTypeDatagram)
	if err != nil {
		return nil, err
	}
	return &datagramConn{st: st, cli: d.cli, remote: m.UDPAddr()}, nil
}

// streamConn adapts a session.Stream to net.Conn and counts traffic.
type streamConn struct {
	*session.Stream
	cli    *client.Client
	remote net.Addr
}

var veilAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}

func (c *streamConn) Read(p []byte) (int, error) {
	n, err := c.Stream.Read(p)
	c.cli.AddTraffic(0, int64(n))
	return n, err
}

func (c *streamConn) Write(p []byte) (int, error) {
	n, err := c.Stream.Write(p)
	c.cli.AddTraffic(int64(n), 0)
	return n, err
}

// Close ends the flow in both directions; tun2socks calls it once
// it is done with the connection, read or not.
func (c *streamConn) Close() error {
	_ = c.Stream.CloseRead()
	return c.Stream.Close()
}

// CloseWrite half-closes (STREAM_CLOSE); reads keep draining.
func (c *streamConn) CloseWrite() error { return c.Stream.Close() }

func (c *streamConn) LocalAddr() net.Addr { return veilAddr }
func (c *streamConn) RemoteAddr() net.Addr {
	if c.remote == nil {
		return veilAddr
	}
	return c.remote
}

// datagramConn adapts a Datagram stream to net.PacketConn.
type datagramConn struct {
	st     *session.Stream
	cli    *client.Client
	remote net.Addr
}

func (c *datagramConn) ReadFrom(p []byte) (int, net.Addr, error) {
	buf, pooled := p, false
	if len(buf) < session.MaxDatagramSize {
		buf, pooled = bufpool.Get(session.MaxDatagramSize), true
		defer bufpool.Put(buf)
	}
	n, err := session.ReadDatagram(c.st, buf)
	if err != nil {
		return 0, nil, err
	}
	if pooled {
		if n > len(p) {
			n = copy(p, buf[:n]) // truncate like a short UDP read
		} else {
			copy(p, buf[:n])
		}
	}
	c.cli.AddTraffic(0, int64(n))
	return n, c.remote, nil
}

func (c *datagramConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	if len(p) > session.MaxDatagramSize {
		return 0, errors.New("mobile: datagram too large")
	}
	if err := session.WriteDatagram(c.st, p); err != nil {
		return 0, err
	}
	c.cli.AddTraffic(int64(len(p)), 0)
	return len(p), nil
}

func (c *datagramConn) Close() error {
	_ = c.st.CloseRead()
	return c.st.Close()
}
func (c *datagramConn) LocalAddr() net.Addr                { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)} }
func (c *datagramConn) SetDeadline(t time.Time) error      { return c.st.SetDeadline(t) }
func (c *datagramConn) SetReadDeadline(t time.Time) error  { return c.st.SetReadDeadline(t) }
func (c *datagramConn) SetWriteDeadline(t time.Time) error { return c.st.SetWriteDeadline(t) }

// connectedPacketConn adapts a connected UDP socket (a direct flow) to
// net.PacketConn: it only talks to remote, which every reply is
// reported from.
type connectedPacketConn struct {
	net.Conn
	remote net.Addr
}

func (c *connectedPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	n, err := c.Read(p)
	return n, c.remote, err
}

func (c *connectedPacketConn) WriteTo(p []byte, _ net.Addr) (int, error) { return c.Write(p) }
