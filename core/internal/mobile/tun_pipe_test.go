// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	M "github.com/xjasonlyu/tun2socks/v2/metadata"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/route"
)

// directDial is one dial the client's direct dialer received; peer is
// the target's end of the connection it returned.
type directDial struct {
	address string
	peer    net.Conn
}

// startOfflineClient runs a client whose server never answers, so
// every tunnelled flow waits for a session that does not come, while
// flows its rules send direct reach dials.
func startOfflineClient(t *testing.T, rules config.DirectRules, dials chan<- directDial) *client.Client {
	t.Helper()
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "127.0.0.1:1"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(server.Public),
		StaticKeyPath:      filepath.Join(t.TempDir(), "client.key"),
		SOCKS5Listen:       "127.0.0.1:0",
		Routing:            rules,
	}
	cli := client.New(cfg, nil, nil)
	cli.SetDirectDialer(func(_ context.Context, network, address string) (net.Conn, error) {
		c, peer := net.Pipe()
		dials <- directDial{address: network + " " + address, peer: peer}
		return c, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = cli.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	deadline := time.Now().Add(5 * time.Second)
	for cli.Router() == nil {
		if time.Now().After(deadline) {
			t.Fatal("client never built its router")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return cli
}

// appStack is the device side of a CallbackPipe: a netstack standing
// in for the apps whose packets iOS hands the packet tunnel provider.
type appStack struct {
	stk *stack.Stack
	ep  *channel.Endpoint
}

// newAppStack wires a netstack at 10.42.0.2 to the pipe's ingest side
// and returns it with the emit callback the pipe answers it through.
func newAppStack(t *testing.T) (*appStack, func([]byte, int)) {
	t.Helper()
	a := &appStack{
		stk: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol},
		}),
		ep: channel.New(512, 1500, ""),
	}
	if err := a.stk.CreateNIC(1, a.ep); err != nil {
		t.Fatal(err)
	}
	addr := tcpip.ProtocolAddress{
		Protocol:          ipv4.ProtocolNumber,
		AddressWithPrefix: tcpip.AddrFrom4([4]byte{10, 42, 0, 2}).WithPrefix(),
	}
	if err := a.stk.AddProtocolAddress(1, addr, stack.AddressProperties{}); err != nil {
		t.Fatal(err)
	}
	a.stk.SetRouteTable([]tcpip.Route{{Destination: header.IPv4EmptySubnet, NIC: 1}})
	t.Cleanup(func() { a.ep.Close(); a.stk.Close() })

	return a, func(packet []byte, _ int) {
		pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		a.ep.InjectInbound(ipv4.ProtocolNumber, pkt)
		pkt.DecRef()
	}
}

// feed pumps the packets the apps send into the pipe until ctx ends.
func (a *appStack) feed(ctx context.Context, pipe *CallbackPipe) {
	for {
		pkt := a.ep.ReadContext(ctx)
		if pkt == nil {
			return
		}
		buf := pkt.ToBuffer()
		pipe.Ingest(buf.Flatten(), 4)
		buf.Release()
		pkt.DecRef()
	}
}

// dial opens a TCP connection from an app to dst.
func (a *appStack) dial(t *testing.T, dst netip.AddrPort) net.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := gonet.DialContextTCP(ctx, a.stk, tcpip.FullAddress{
		NIC:  1,
		Addr: tcpip.AddrFrom4(dst.Addr().As4()),
		Port: dst.Port(),
	}, ipv4.ProtocolNumber)
	if err != nil {
		t.Fatalf("dial %v: %v", dst, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// TestCallbackPipeRoutesFlowsByTheClientRules: on the iOS pipe a flow
// into a direct network reaches the client's direct dialer with the
// app's bytes intact, while any other flow takes the tunnel and never
// touches it.
func TestCallbackPipeRoutesFlowsByTheClientRules(t *testing.T) {
	dials := make(chan directDial, 4)
	cli := startOfflineClient(t, config.DirectRules{DirectCIDRs: []string{"192.0.2.0/24"}}, dials)
	apps, emit := newAppStack(t)
	pipe, err := AttachCallback(emit, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipe.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go apps.feed(ctx, pipe)

	tunnelled := apps.dial(t, netip.MustParseAddrPort("198.51.100.7:443"))
	if _, err := tunnelled.Write([]byte("to the exit")); err != nil {
		t.Fatal(err)
	}

	direct := apps.dial(t, netip.MustParseAddrPort("192.0.2.9:443"))
	if _, err := direct.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	var d directDial
	select {
	case d = <-dials:
	case <-time.After(5 * time.Second):
		t.Fatal("the flow into the direct network never reached the direct dialer")
	}
	if d.address != "tcp 192.0.2.9:443" {
		t.Fatalf("direct dial = %q, want tcp 192.0.2.9:443", d.address)
	}
	got := make([]byte, len("hello"))
	if _, err := io.ReadFull(d.peer, got); err != nil || string(got) != "hello" {
		t.Fatalf("target read %q, %v", got, err)
	}
	if _, err := d.peer.Write([]byte("welcome")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, len("welcome"))
	if _, err := io.ReadFull(direct, reply); err != nil || string(reply) != "welcome" {
		t.Fatalf("app read %q, %v", reply, err)
	}

	// With no session the tunnel gives up on the other flow after
	// sessionWait, and the pipe drops it.
	_ = tunnelled.SetReadDeadline(time.Now().Add(sessionWait + 5*time.Second))
	if _, err := tunnelled.Read(make([]byte, 1)); err == nil {
		t.Fatal("the tunnelled flow got data with no session")
	}
	select {
	case d := <-dials:
		t.Fatalf("a flow outside the direct rules was dialed direct: %q", d.address)
	default:
	}
}

// TestPipeDialerHonoursServerRequiredRules: the dialer every pipe
// installs (Android's included) routes each flow, so with no local
// rules a target the server requires direct still goes direct.
func TestPipeDialerHonoursServerRequiredRules(t *testing.T) {
	dials := make(chan directDial, 1)
	cli := startOfflineClient(t, config.DirectRules{}, dials)
	required, err := route.New(nil, []string{"192.0.2.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	cli.Router().SetRequired(required)

	conn, err := newSessionDialer(cli).DialContext(t.Context(), &M.Metadata{
		Network: M.TCP,
		SrcIP:   netip.MustParseAddr("10.42.0.2"), SrcPort: 50000,
		DstIP: netip.MustParseAddr("192.0.2.9"), DstPort: 443,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	select {
	case d := <-dials:
		if d.address != "tcp 192.0.2.9:443" {
			t.Fatalf("direct dial = %q, want tcp 192.0.2.9:443", d.address)
		}
	default:
		t.Fatal("a target the server requires direct took the tunnel")
	}
}
