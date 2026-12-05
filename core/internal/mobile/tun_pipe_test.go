// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	t2slog "github.com/xjasonlyu/tun2socks/v2/log"
	M "github.com/xjasonlyu/tun2socks/v2/metadata"
	wgtun "golang.zx2c4.com/wireguard/tun"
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

// appStack is the device side of a pipe: a netstack standing in for
// the apps whose packets the OS hands the TUN.
type appStack struct {
	stk *stack.Stack
	ep  *channel.Endpoint
}

// newAppStack builds a netstack at 10.42.0.2 whose packets go nowhere
// until feed sends them on.
func newAppStack(t *testing.T) *appStack {
	t.Helper()
	a := &appStack{
		stk: stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol},
		}),
		ep: channel.New(512, MTU, ""),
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
	return a
}

// deliver hands the apps one packet the pipe sent them.
func (a *appStack) deliver(packet []byte) {
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
	a.ep.InjectInbound(ipv4.ProtocolNumber, pkt)
	pkt.DecRef()
}

// feed passes each packet the apps send to sink until ctx ends.
func (a *appStack) feed(ctx context.Context, sink func([]byte)) {
	for {
		pkt := a.ep.ReadContext(ctx)
		if pkt == nil {
			return
		}
		buf := pkt.ToBuffer()
		sink(buf.Flatten())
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

// fakeUTUN is a wireguard-go TUN device framed like darwin's utun: it
// reads and writes each packet offset bytes into its buffer and needs
// the 4 bytes before it for the address family. Read parks until a
// packet comes or Close.
type fakeUTUN struct {
	in, out chan []byte
	closed  chan struct{}
	closes  atomic.Int32
}

func newFakeUTUN() *fakeUTUN {
	return &fakeUTUN{in: make(chan []byte, 64), out: make(chan []byte, 64), closed: make(chan struct{})}
}

func (f *fakeUTUN) Read(bufs [][]byte, sizes []int, offset int) (int, error) {
	if offset < utunHeader {
		return 0, io.ErrShortBuffer
	}
	select {
	case p := <-f.in:
		copy(bufs[0][offset-utunHeader:], []byte{0, 0, 0, 2}) // AF_INET
		sizes[0] = copy(bufs[0][offset:], p)
		return 1, nil
	case <-f.closed:
		return 0, os.ErrClosed
	}
}

func (f *fakeUTUN) Write(bufs [][]byte, offset int) (int, error) {
	if offset < utunHeader {
		return 0, io.ErrShortBuffer
	}
	for i, buf := range bufs {
		select {
		case f.out <- bytes.Clone(buf[offset:]):
		case <-f.closed:
			return i, os.ErrClosed
		}
	}
	return len(bufs), nil
}

func (f *fakeUTUN) Close() error {
	if f.closes.Add(1) == 1 {
		close(f.closed)
	}
	return nil
}

func (f *fakeUTUN) File() *os.File             { return nil }
func (f *fakeUTUN) MTU() (int, error)          { return MTU, nil }
func (f *fakeUTUN) Name() (string, error)      { return "utun9", nil }
func (f *fakeUTUN) Events() <-chan wgtun.Event { return nil }
func (f *fakeUTUN) BatchSize() int             { return 1 }

// attachUTUN runs a pipe on utun, as AttachFD runs one on iOS's utun
// socket, and wires utun to apps.
func attachUTUN(t *testing.T, cli *client.Client, utun *fakeUTUN, apps *appStack, logger *slog.Logger) *FDPipe {
	t.Helper()
	dev, err := newWGDevice(utun, utunHeader)
	if err != nil {
		t.Fatal(err)
	}
	pipe, err := attachDevice(dev, cli, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipe.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go apps.feed(ctx, func(p []byte) {
		select {
		case utun.in <- bytes.Clone(p):
		case <-ctx.Done():
		}
	})
	go func() {
		for {
			select {
			case p := <-utun.out:
				apps.deliver(p)
			case <-ctx.Done():
				return
			}
		}
	}()
	return pipe
}

// TestUTUNPipeRoutesFlowsByTheClientRules: on the iOS pipe a flow into
// a direct network reaches the client's direct dialer with the app's
// bytes intact, while any other flow takes the tunnel and never
// touches it.
func TestUTUNPipeRoutesFlowsByTheClientRules(t *testing.T) {
	dials := make(chan directDial, 4)
	cli := startOfflineClient(t, config.DirectRules{DirectCIDRs: []string{"192.0.2.0/24"}}, dials)
	apps := newAppStack(t)
	attachUTUN(t, cli, newFakeUTUN(), apps, nil)
	assertRoutesByTheClientRules(t, apps, dials)
}

// assertRoutesByTheClientRules has apps open a flow into the direct
// network 192.0.2.0/24, which must reach dials, and one outside it,
// which must not.
func assertRoutesByTheClientRules(t *testing.T, apps *appStack, dials <-chan directDial) {
	t.Helper()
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

// TestUTUNPipeCloseWakesTheReader: Close returns while the device's
// Read is parked, closing the device once, so veil_destroy cannot hang
// on an idle tunnel.
func TestUTUNPipeCloseWakesTheReader(t *testing.T) {
	cli := startOfflineClient(t, config.DirectRules{}, make(chan directDial))
	utun := newFakeUTUN()
	pipe := attachUTUN(t, cli, utun, newAppStack(t), nil)

	closed := make(chan struct{})
	go func() { pipe.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hung on a parked read")
	}
	if n := utun.closes.Load(); n != 1 {
		t.Fatalf("device closed %d times, want 1", n)
	}
}

// syncBuffer is a log sink safe for the pipe's goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// TestPipeLogsThroughputWhileTrafficFlows: the session log carries the
// pipe's rates for device tests to read, and names no address.
func TestPipeLogsThroughputWhileTrafficFlows(t *testing.T) {
	interval, every := throughputInterval, sampleInterval
	throughputInterval, sampleInterval = 20*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { throughputInterval, sampleInterval = interval, every })

	dials := make(chan directDial, 1)
	cli := startOfflineClient(t, config.DirectRules{DirectCIDRs: []string{"192.0.2.0/24"}}, dials)
	apps := newAppStack(t)
	var out syncBuffer
	attachUTUN(t, cli, newFakeUTUN(), apps, slog.New(slog.NewTextHandler(&out, nil)))

	conn := apps.dial(t, netip.MustParseAddrPort("192.0.2.9:443"))
	if _, err := conn.Write([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	// The target takes the bytes and hangs up, so the flow ends and
	// Close need not wait for it.
	select {
	case d := <-dials:
		if _, err := io.ReadFull(d.peer, make([]byte, len("hello"))); err != nil {
			t.Fatal(err)
		}
		_ = d.peer.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("the flow never reached the direct dialer")
	}
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "tun throughput") {
		if time.Now().After(deadline) {
			t.Fatalf("no throughput line:\n%s", out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := out.String()
	for _, want := range []string{"rx_pkt_s=", "rx_bytes_s=", "tx_pkt_s=", "tx_bytes_s=", "gc=", "heap_mib=", "goroutines="} {
		if !strings.Contains(got, want) {
			t.Errorf("throughput line lacks %s:\n%s", want, got)
		}
	}
	for _, leak := range []string{"10.42.0.2", "192.0.2.9"} {
		if strings.Contains(got, leak) {
			t.Errorf("log leaks %q:\n%s", leak, got)
		}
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

// TestAttachFDFailureReturnsAndFreesTheSlot: an fd tun2socks cannot
// use is an error for the host to show, not an exit of the app.
func TestAttachFDFailureReturnsAndFreesTheSlot(t *testing.T) {
	cli := startOfflineClient(t, config.DirectRules{}, make(chan directDial))
	if _, err := AttachFD(1<<20, cli, nil); err == nil {
		t.Fatal("AttachFD accepted an fd that is not open")
	}
	if !pipeActive.CompareAndSwap(false, true) {
		t.Fatal("the failed attach kept the pipe slot")
	}
	pipeActive.Store(false)
}

// TestEngineLogsHideTrafficDestinations: tun2socks names each flow's
// destination in its warnings; the session log keeps the warning
// without the addresses.
func TestEngineLogsHideTrafficDestinations(t *testing.T) {
	var out bytes.Buffer
	useEngineLogger(slog.New(slog.NewTextHandler(&out, nil)))
	t2slog.Warnf("[TCP] dial %s: %v", "203.0.113.7:443", errors.New("dial tcp 203.0.113.7:443: connection refused"))
	t2slog.Warnf("[UDP] symmetric NAT %s->%s: drop packet from %s", "10.42.0.2:5000", "[2001:db8::1]:443", "198.51.100.1:443")

	got := out.String()
	for _, want := range []string{"[TCP] dial", "connection refused", "symmetric NAT"} {
		if !strings.Contains(got, want) {
			t.Errorf("log lost %q:\n%s", want, got)
		}
	}
	for _, leak := range []string{"203.0.113.7", "10.42.0.2", "2001:db8::1", "198.51.100.1"} {
		if strings.Contains(got, leak) {
			t.Errorf("log leaks %q:\n%s", leak, got)
		}
	}
}

// countingDevice is a TUN device that counts how often it is closed.
type countingDevice struct {
	*channel.Endpoint
	closes atomic.Int32
}

func (d *countingDevice) Name() string { return "counting" }
func (d *countingDevice) Type() string { return "counting" }
func (d *countingDevice) Close() {
	d.closes.Add(1)
	d.Endpoint.Close()
}

// TestFDPipeClosesItsDeviceOnce: closing an fd twice can close a
// number the process has since handed to someone else, which Android's
// fdsan aborts the app for.
func TestFDPipeClosesItsDeviceOnce(t *testing.T) {
	cli := startOfflineClient(t, config.DirectRules{}, make(chan directDial))
	dev := &countingDevice{Endpoint: channel.New(16, MTU, "")}
	pipe, err := attachDevice(dev, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	pipe.Close()
	if n := dev.closes.Load(); n != 1 {
		t.Fatalf("device closed %d times, want 1", n)
	}
}

// TestPipeBoundsEachFlowsBuffers: the netstack holds at most
// flowBuffer of a flow's data each way, however fast the far end
// sends and however slowly the app reads: every flow's buffers are the
// extension's memory, and iOS kills it at about 50 MB.
func TestPipeBoundsEachFlowsBuffers(t *testing.T) {
	const flows = 4
	dials := make(chan directDial, flows)
	cli := startOfflineClient(t, config.DirectRules{DirectCIDRs: []string{"192.0.2.0/24"}}, dials)
	apps := newAppStack(t)
	pipe := attachUTUN(t, cli, newFakeUTUN(), apps, nil)

	for i := range flows {
		conn := apps.dial(t, netip.AddrPortFrom(netip.MustParseAddr("192.0.2.9"), uint16(1000+i)))
		if _, err := conn.Write([]byte("GET")); err != nil {
			t.Fatal(err)
		}
		d := <-dials
		go func() {
			chunk := make([]byte, 64<<10)
			for {
				if _, err := d.peer.Write(chunk); err != nil {
					return
				}
			}
		}()
		go func() {
			buf := make([]byte, 16<<10)
			for {
				if _, err := conn.Read(buf); err != nil {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
		}()
	}
	time.Sleep(time.Second)

	seen := 0
	for _, te := range pipe.stk.RegisteredEndpoints() {
		ep, ok := te.(tcpip.Endpoint)
		if !ok {
			continue
		}
		seen++
		opts := ep.SocketOptions()
		if snd, rcv := opts.GetSendBufferSize(), opts.GetReceiveBufferSize(); snd > flowBuffer || rcv > flowBuffer {
			t.Errorf("a flow buffers %d B to the app and %d B from it, want at most %d each", snd, rcv, flowBuffer)
		}
	}
	if seen < flows {
		t.Fatalf("found %d of the %d flows in the netstack", seen, flows)
	}
}
