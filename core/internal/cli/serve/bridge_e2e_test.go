// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// --- helpers ---------------------------------------------------------

func freePort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func writeKey(t *testing.T, dir, name string) (path string, kp *crypto.Keypair) {
	t.Helper()
	kp, _ = crypto.GenerateKeypair()
	path = filepath.Join(dir, name)
	body := base64.StdEncoding.EncodeToString(kp.Private) + "\n" + base64.StdEncoding.EncodeToString(kp.Public) + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, kp
}

func writeFile(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// countingProxy is a TCP relay that counts the connections it relays to
// the exit, and bytes — it sits on the bridge→exit link.
type countingProxy struct {
	addr  string
	conns atomic.Int32
	bytes atomic.Int64
	mu    sync.Mutex
	live  []net.Conn
}

// kill abruptly closes every connection currently relayed.
func (p *countingProxy) kill() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.live {
		_ = c.Close()
	}
	p.live = nil
}

func startCountingProxy(t *testing.T, to string) *countingProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	p := &countingProxy{addr: ln.Addr().String()}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			u, err := net.Dial("tcp", to)
			if err != nil {
				// The exit is not up yet: the bridge retries, and the
				// attempt is no link it keeps.
				_ = c.Close()
				continue
			}
			p.conns.Add(1)
			p.mu.Lock()
			p.live = append(p.live, c, u)
			p.mu.Unlock()
			cp := func(dst, src net.Conn) {
				buf := make([]byte, 32*1024)
				for {
					n, err := src.Read(buf)
					if n > 0 {
						p.bytes.Add(int64(n))
						if _, werr := dst.Write(buf[:n]); werr != nil {
							break
						}
					}
					if err != nil {
						break
					}
				}
				_ = dst.Close()
			}
			go cp(u, c)
			go cp(c, u)
		}
	}()
	return p
}

// echoServer echoes, or on a first byte 'D' streams n bytes (uint32 BE).
func echoServer(t *testing.T, addr string) string {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Skipf("cannot listen on %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				var b [1]byte
				if _, err := io.ReadFull(c, b[:]); err != nil {
					return
				}
				if b[0] == 'D' {
					var n [4]byte
					if _, err := io.ReadFull(c, n[:]); err != nil {
						return
					}
					_, _ = io.CopyN(c, rand.Reader, int64(binary.BigEndian.Uint32(n[:])))
					return
				}
				_, _ = c.Write(b[:])
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return ln.Addr().String()
}

func socksConnect(proxy, target string) (net.Conn, error) {
	c, err := net.DialTimeout("tcp", proxy, 3*time.Second)
	if err != nil {
		return nil, err
	}
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	host, ps, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(ps)
	req := []byte{5, 1, 0, 5, 1, 0}
	req = appendSocksAddr(req, host, port)
	if _, err := c.Write(req); err != nil {
		c.Close()
		return nil, err
	}
	var resp [12]byte
	if _, err := io.ReadFull(c, resp[:]); err != nil || resp[3] != 0 {
		c.Close()
		return nil, fmt.Errorf("socks connect failed: %v rep=%d", err, resp[3])
	}
	return c, nil
}

// appendSocksAddr appends a SOCKS5 ATYP+address+port: IPv4 for an
// IPv4 literal, a domain name otherwise.
func appendSocksAddr(b []byte, host string, port int) []byte {
	if ip := net.ParseIP(host).To4(); ip != nil {
		b = append(append(b, 1), ip...)
	} else {
		b = append(append(b, 3, byte(len(host))), host...)
	}
	return append(b, byte(port>>8), byte(port))
}

// echoThrough sends msg through the SOCKS proxy to target and checks
// the echo.
func echoThrough(proxy, target string, msg []byte) error {
	c, err := socksConnect(proxy, target)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err := c.Write(msg); err != nil {
		return err
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(c, got); err != nil {
		return err
	}
	if !bytes.Equal(got, msg) {
		return fmt.Errorf("echo mismatch")
	}
	return nil
}

func downloadThrough(proxy, target string, n int) error {
	c, err := socksConnect(proxy, target)
	if err != nil {
		return err
	}
	defer c.Close()
	req := []byte{'D', 0, 0, 0, 0}
	binary.BigEndian.PutUint32(req[1:], uint32(n))
	if _, err := c.Write(req); err != nil {
		return err
	}
	got, err := io.Copy(io.Discard, c)
	if got != int64(n) {
		return fmt.Errorf("downloaded %d/%d: %v", got, n, err)
	}
	return nil
}

func waitUntil(t *testing.T, what string, timeout time.Duration, f func() error) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var err error
	for time.Now().Before(deadline) {
		if err = f(); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s: %v", what, err)
}

func startClient(t *testing.T, ctx context.Context, cfg *config.ClientConfig) {
	t.Helper()
	c := client.New(cfg, nil, nil)
	go func() { _ = c.Run(ctx) }()
}

// realityTarget is a local TLS site standing in for the Reality cover.
func realityTarget(t *testing.T) string {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "cover site")
	}))
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.Listener.Addr().String()
}

// world is exit + bridge + their keys.
type world struct {
	dir                 string
	exitKP, bridgeKP    *crypto.Keypair
	userKP, localUserKP *crypto.Keypair
	exitAddr, bridgeAdr string
	link                *countingProxy
}

// bring up an exit (reality) and a bridge (reality, tunnel+relay)
// whose upstream link to the exit runs through a counting proxy.
// exitExtra and bridgeExtra are appended to the respective YAML.
func newWorld(t *testing.T, ctx context.Context, exitExtra, bridgeExtra string) *world {
	t.Helper()
	w := &world{dir: t.TempDir()}
	cover := realityTarget(t)

	// --- exit ---
	exitKeyPath, exitKP := writeKey(t, w.dir, "exit.key")
	_, bridgeKP := writeKey(t, w.dir, "bridge-as-client.key")
	_, userKP := writeKey(t, w.dir, "user.key")
	_, localUserKP := writeKey(t, w.dir, "local-user.key")
	w.exitKP, w.bridgeKP, w.userKP, w.localUserKP = exitKP, bridgeKP, userKP, localUserKP
	w.exitAddr = freePort(t)
	exitAuth := writeFile(t, filepath.Join(w.dir, "exit_auth"),
		crypto.EncodePublicKey(bridgeKP.Public)+"\n"+crypto.EncodePublicKey(userKP.Public)+"\n")
	exitCfg := writeFile(t, filepath.Join(w.dir, "exit.yaml"), fmt.Sprintf(`transports:
  - type: reality
    listen: %q
    target_sni: "example.com"
    target_addr: %q
static_key_path: %q
authorized_keys_path: %q
allow_private_targets: true
%s`, w.exitAddr, cover, exitKeyPath, exitAuth, exitExtra))
	go func() { _ = run(ctx, exitCfg, "", nil) }()

	// --- bridge ---
	w.link = startCountingProxy(t, w.exitAddr)
	upLink, err := sharelink.Encode(&config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportReality, Addr: w.link.addr, SNI: "example.com"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(exitKP.Public),
		StaticKeyInlineB64: base64.StdEncoding.EncodeToString(bridgeKP.Private),
	})
	if err != nil {
		t.Fatal(err)
	}
	bridgeKeyPath, _ := writeKey(t, w.dir, "bridge.key")
	bkp, _ := crypto.LoadOrCreateKeypair(bridgeKeyPath)
	w.bridgeKP = bkp // the bridge's own server identity (relay clients pin this)
	bridgeAuth := writeFile(t, filepath.Join(w.dir, "bridge_auth"), crypto.EncodePublicKey(localUserKP.Public)+"\n")
	w.bridgeAdr = freePort(t)
	bridgeCfg := writeFile(t, filepath.Join(w.dir, "bridge.yaml"), fmt.Sprintf(`transports:
  - type: reality
    listen: %q
    target_sni: "example.com"
    target_addr: %q
    tunnel: true
static_key_path: %q
authorized_keys_path: %q
allow_private_targets: true
upstreams:
  - name: exit
    link: %q
    connections: 2
%s`, w.bridgeAdr, cover, bridgeKeyPath, bridgeAuth, upLink, bridgeExtra))
	go func() { _ = run(ctx, bridgeCfg, "", nil) }()
	return w
}

func clientCfg(server string, serverPub []byte, kp *crypto.Keypair, socks string) *config.ClientConfig {
	return &config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportReality, Addr: server, SNI: "example.com", Fingerprint: "rotate"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(serverPub),
		StaticKeyInlineB64: base64.StdEncoding.EncodeToString(kp.Private),
		SOCKS5Listen:       socks,
	}
}

// --- tests -----------------------------------------------------------

// TestBridgeTunnelMode: users pinned to the EXIT's key connect to the
// bridge; the bridge forwards their sessions blind over at most
// `connections` multiplexed links.
func TestBridgeTunnelMode(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "", "")
	echo := echoServer(t, "127.0.0.1:0")

	// Three independent clients, each its own session through the bridge.
	var socks []string
	for i := 0; i < 3; i++ {
		s := freePort(t)
		socks = append(socks, s)
		startClient(t, ctx, clientCfg(w.bridgeAdr, w.exitKP.Public, w.userKP, s))
	}
	for _, s := range socks {
		waitUntil(t, "tunnel echo via "+s, 20*time.Second, func() error {
			return echoThrough(s, echo, []byte("hello through the tunnel"))
		})
	}

	// Many parallel flows from all clients.
	var wg sync.WaitGroup
	errs := make(chan error, 60)
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%3 == 0 {
				errs <- downloadThrough(socks[i%len(socks)], echo, 256*1024)
				return
			}
			msg := make([]byte, 4096+i)
			_, _ = rand.Read(msg)
			msg[0] = 'E' // a leading 'D' would make echoServer answer as a download
			errs <- echoThrough(socks[i%len(socks)], echo, msg)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := w.link.conns.Load(); n > 2 {
		t.Fatalf("bridge→exit used %d TCP connections for 3 sessions / 63 flows; want ≤ 2 (multiplexed)", n)
	}
}

// TestBridgeRelayModeAndRouting: users of the BRIDGE's key are
// terminated on the bridge; their flows go to the exit over the
// multiplexed link, except direct-routed targets.
func TestBridgeRelayModeAndRouting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "", `routing:
  direct_cidrs: ["127.0.0.1/32"]
`)
	direct := echoServer(t, "127.0.0.1:0")
	viaExit := echoServer(t, "127.0.0.2:0") // loopback alias: not in direct_cidrs

	s := freePort(t)
	startClient(t, ctx, clientCfg(w.bridgeAdr, w.bridgeKP.Public, w.localUserKP, s))
	waitUntil(t, "relay echo", 20*time.Second, func() error {
		return echoThrough(s, viaExit, []byte("via exit"))
	})

	before := w.link.bytes.Load()
	if err := downloadThrough(s, viaExit, 1<<20); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if moved := w.link.bytes.Load() - before; moved < 1<<20 {
		t.Fatalf("upstream-routed download moved only %d bytes over the bridge link", moved)
	}

	before = w.link.bytes.Load()
	if err := downloadThrough(s, direct, 1<<20); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if moved := w.link.bytes.Load() - before; moved > 128*1024 {
		t.Fatalf("direct-routed download still crossed the bridge link (%d bytes)", moved)
	}
	if n := w.link.conns.Load(); n > 2 {
		t.Fatalf("bridge→exit used %d TCP connections, want ≤ 2", n)
	}
}

// TestBridgeSurvivesLinkLoss: upstream sessions reconnect and new
// flows work again after the bridge→exit link breaks.
func TestBridgeSurvivesLinkLoss(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "", "")
	echo := echoServer(t, "127.0.0.1:0")
	s := freePort(t)
	startClient(t, ctx, clientCfg(w.bridgeAdr, w.bridgeKP.Public, w.localUserKP, s))
	waitUntil(t, "relay echo", 20*time.Second, func() error { return echoThrough(s, echo, []byte("x")) })

	// Cut every bridge→exit connection at once.
	oldConns := w.link.conns.Load()
	w.link.kill()
	waitUntil(t, "echo after link loss", 30*time.Second, func() error { return echoThrough(s, echo, []byte("again")) })
	if w.link.conns.Load() <= oldConns {
		t.Fatal("upstream did not reconnect")
	}
}

// startExit brings up a standalone exit (reality) authorising pubs;
// extra is appended to its YAML.
func startExit(t *testing.T, ctx context.Context, dir, name, cover, extra string, pubs ...[]byte) (addr string, kp *crypto.Keypair) {
	t.Helper()
	keyPath, kp := writeKey(t, dir, name+".key")
	var auth string
	for _, p := range pubs {
		auth += crypto.EncodePublicKey(p) + "\n"
	}
	authPath := writeFile(t, filepath.Join(dir, name+"_auth"), auth)
	addr = freePort(t)
	cfg := writeFile(t, filepath.Join(dir, name+".yaml"), fmt.Sprintf(`transports:
  - type: reality
    listen: %q
    target_sni: "example.com"
    target_addr: %q
static_key_path: %q
authorized_keys_path: %q
allow_private_targets: true
%s`, addr, cover, keyPath, authPath, extra))
	go func() { _ = run(ctx, cfg, "", nil) }()
	return addr, kp
}

// TestBridgeTunnelRoutesByExitKey: one bridge, two exits; each tunnel
// client lands on the exit whose key it pinned (picked from the
// Reality auth secret), never on the other one.
func TestBridgeTunnelRoutesByExitKey(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	cover := realityTarget(t)
	_, bridgeAsClient := writeKey(t, dir, "bridge-client.key")
	_, user := writeKey(t, dir, "user.key")
	exitA, kpA := startExit(t, ctx, dir, "exitA", cover, "", bridgeAsClient.Public, user.Public)
	exitB, kpB := startExit(t, ctx, dir, "exitB", cover, "", bridgeAsClient.Public, user.Public)
	linkA, linkB := startCountingProxy(t, exitA), startCountingProxy(t, exitB)

	mkLink := func(addr string, exit *crypto.Keypair) string {
		l, err := sharelink.Encode(&config.ClientConfig{
			Servers:            []config.ClientServer{{Type: config.TransportReality, Addr: addr, SNI: "example.com"}},
			ServerStaticKeyB64: crypto.EncodePublicKey(exit.Public),
			StaticKeyInlineB64: base64.StdEncoding.EncodeToString(bridgeAsClient.Private),
		})
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	bridgeKey, _ := writeKey(t, dir, "bridge.key")
	bridgeAuth := writeFile(t, filepath.Join(dir, "bridge_auth"), "")
	bridgeAddr := freePort(t)
	bridgeCfg := writeFile(t, filepath.Join(dir, "bridge.yaml"), fmt.Sprintf(`transports:
  - type: reality
    listen: %q
    target_sni: "example.com"
    target_addr: %q
    tunnel: true
static_key_path: %q
authorized_keys_path: %q
upstreams:
  - name: a
    link: %q
    connections: 1
  - name: b
    link: %q
    connections: 1
`, bridgeAddr, cover, bridgeKey, bridgeAuth, mkLink(linkA.addr, kpA), mkLink(linkB.addr, kpB)))
	go func() { _ = run(ctx, bridgeCfg, "", nil) }()

	echo := echoServer(t, "127.0.0.1:0")
	socksB := freePort(t)
	startClient(t, ctx, clientCfg(bridgeAddr, kpB.Public, user, socksB))
	waitUntil(t, "tunnel to exit B", 20*time.Second, func() error { return echoThrough(socksB, echo, []byte("b")) })

	a0, b0 := linkA.bytes.Load(), linkB.bytes.Load()
	if err := downloadThrough(socksB, echo, 1<<20); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if db := linkB.bytes.Load() - b0; db < 1<<20 {
		t.Fatalf("exit B link moved %d bytes, want ≥ 1 MiB", db)
	}
	if da := linkA.bytes.Load() - a0; da > 64*1024 {
		t.Fatalf("exit A link moved %d bytes for a client of exit B", da)
	}
}
