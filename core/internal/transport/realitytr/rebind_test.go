package realitytr

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/redstone-md/veil/core/internal/forward"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
)

// probeRequest is what a prober sends: not a Reality ClientHello, so it
// is spliced to the target.
const probeRequest = "GET / HTTP/1.0\r\n\r\n"

// flipDNS is a DNS server on loopback that answers every A query with the
// address last stored in a, the way a name's owner can repoint it at will.
type flipDNS struct {
	a    atomic.Pointer[netip.Addr]
	conn net.PacketConn
}

func newFlipDNS(t *testing.T, first netip.Addr) *flipDNS {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	d := &flipDNS{conn: conn}
	d.a.Store(&first)
	go d.serve()
	return d
}

func (d *flipDNS) serve() {
	buf := make([]byte, 512)
	for {
		n, from, err := d.conn.ReadFrom(buf)
		if err != nil {
			return
		}
		var q dnsmessage.Message
		if q.Unpack(buf[:n]) != nil || len(q.Questions) != 1 {
			continue
		}
		answer := dnsmessage.Message{
			Header:    dnsmessage.Header{ID: q.ID, Response: true, Authoritative: true},
			Questions: q.Questions,
		}
		if qn := q.Questions[0]; qn.Type == dnsmessage.TypeA {
			answer.Answers = []dnsmessage.Resource{{
				Header: dnsmessage.ResourceHeader{Name: qn.Name, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
				Body:   &dnsmessage.AResource{A: d.a.Load().As4()},
			}}
		}
		if out, err := answer.Pack(); err == nil {
			_, _ = d.conn.WriteTo(out, from)
		}
	}
}

// resolver resolves every name through d.
func (d *flipDNS) resolver() *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var nd net.Dialer
		return nd.DialContext(ctx, "udp", d.conn.LocalAddr().String())
	}}
}

// A Reality target name that passed the profile check and is then pointed
// at the node itself must not splice probes to the node's local services:
// the target dialer vets the address of every connection.
func TestReboundTargetDoesNotReachLocalServices(t *testing.T) {
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = local.Close() })
	go func() {
		for {
			c, err := local.Accept()
			if err != nil {
				return
			}
			// Read the probe's request first: closing with unread
			// data resets the connection, which can drop the answer.
			_, _ = io.ReadFull(c, make([]byte, len(probeRequest)))
			_, _ = c.Write([]byte("node-local secret"))
			_ = c.Close()
		}
	}()
	_, port, _ := net.SplitHostPort(local.Addr().String())
	target := net.JoinHostPort("rebind.test", port)

	dns := newFlipDNS(t, netip.MustParseAddr("93.184.215.14"))
	res := dns.resolver()
	profile := nodeprofile.Settings{Transports: []nodeprofile.Transport{
		{Type: "reality", Listen: ":443", TargetSNI: "www.example.com", TargetAddr: target},
	}}
	if err := profile.CheckTargets(context.Background(), res.LookupNetIP); err != nil {
		t.Fatalf("the public answer was refused: %v", err)
	}
	loopback := netip.MustParseAddr("127.0.0.1")
	dns.a.Store(&loopback)

	secret, err := DeriveAuthSecret(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(ListenConfig{
		Addr: "127.0.0.1:0", Secret: secret, TargetSNI: "www.example.com", TargetAddr: target,
		Dialer: &net.Dialer{Resolver: res, Control: forward.PublicOnly},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	probe, err := net.Dial("tcp", ln.tcpLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	_ = probe.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := probe.Write([]byte(probeRequest)); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(probe)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("the probe was spliced to a node-local service and read %q", got)
	}
}
