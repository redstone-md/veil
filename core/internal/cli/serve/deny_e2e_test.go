// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/proxy"
	"github.com/redstone-md/veil/core/internal/session"
)

// logSink collects the default slog logger's records as JSON lines.
type logSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

// captureLogs routes slog.Default, debug level included, into a sink
// for the rest of the test. Servers started afterwards log there.
func captureLogs(t *testing.T) *logSink {
	t.Helper()
	s := &logSink{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(s, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return s
}

// find returns the first record logged with msg whose attrs include
// every key/value of match.
func (s *logSink) find(msg string, match map[string]any) (map[string]any, error) {
	s.mu.Lock()
	lines := strings.Split(s.buf.String(), "\n")
	s.mu.Unlock()
next:
	for _, l := range lines {
		var rec map[string]any
		if json.Unmarshal([]byte(l), &rec) != nil || rec["msg"] != msg {
			continue
		}
		for k, v := range match {
			if rec[k] != v {
				continue next
			}
		}
		return rec, nil
	}
	return nil, fmt.Errorf("no %q record with %v", msg, match)
}

// denial returns the info-level policy-denial record logged for the
// name target.
func (s *logSink) denial(target string) (map[string]any, error) {
	return s.find("stream denied by policy", map[string]any{"target": target})
}

// denialOf returns the denial of target, of any kind: the info record
// (which names the target only if it is a name) and the debug record
// that carries the target and the address it resolved to.
func (s *logSink) denialOf(target string) (info, debug map[string]any, err error) {
	if debug, err = s.find("denied stream destination", map[string]any{"target": target}); err != nil {
		return nil, nil, err
	}
	info, err = s.find("stream denied by policy", map[string]any{"stream": debug["stream"], "peer": debug["peer"]})
	return info, debug, err
}

// assertRefusedFast opens a SOCKS5 CONNECT to target and expects the
// stream to end at once, without any data.
func assertRefusedFast(t *testing.T, socks, target string) {
	t.Helper()
	start := time.Now()
	c, err := socksConnect(socks, target)
	if err == nil {
		_, _ = c.Write([]byte("x"))
		var b [1]byte
		n, rerr := c.Read(b[:])
		c.Close()
		if rerr == nil || n > 0 {
			t.Fatalf("%s: stream stayed open (read %d bytes)", target, n)
		}
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("%s: refusal took %v, want an immediate close", target, d)
	}
}

// socksUDP is one SOCKS5 UDP ASSOCIATE: a socket wired to the relay
// the proxy bound for it. The association lives until the test ends.
type socksUDP struct {
	relay *net.UDPConn
}

// associateUDP opens a SOCKS5 UDP ASSOCIATE on socks.
func associateUDP(t *testing.T, socks string) *socksUDP {
	t.Helper()
	ctrl, err := net.DialTimeout("tcp", socks, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ctrl.Close() })
	_ = ctrl.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := ctrl.Write([]byte{5, 1, 0, 5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		t.Fatal(err)
	}
	var resp [12]byte // method choice + IPv4 reply
	if _, err := io.ReadFull(ctrl, resp[:]); err != nil || resp[3] != 0 || resp[5] != 1 {
		t.Fatalf("udp associate failed: %v %v", err, resp)
	}
	_ = ctrl.SetDeadline(time.Time{})
	relay := &net.UDPAddr{IP: net.IP(resp[6:10]), Port: int(resp[10])<<8 | int(resp[11])}
	u, err := net.DialUDP("udp", nil, relay)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = u.Close() })
	return &socksUDP{relay: u}
}

// header is the SOCKS5 UDP request header addressing target.
func (a *socksUDP) header(target string) []byte {
	host, ps, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(ps)
	return appendSocksAddr([]byte{0, 0, 0}, host, port)
}

// send sends one datagram to target.
func (a *socksUDP) send(target string, payload []byte) error {
	_, err := a.relay.Write(append(a.header(target), payload...))
	return err
}

// echo sends payload to target and waits for it to come back.
func (a *socksUDP) echo(target string, payload []byte) error {
	if err := a.send(target, payload); err != nil {
		return err
	}
	return a.expect(target, payload)
}

// expect waits for the next datagram and checks that it is payload,
// framed as coming from target.
func (a *socksUDP) expect(target string, payload []byte) error {
	want := append(a.header(target), payload...)
	buf := make([]byte, 64*1024)
	_ = a.relay.SetReadDeadline(time.Now().Add(3 * time.Second))
	n, err := a.relay.Read(buf)
	if err != nil {
		return err
	}
	if !bytes.Equal(buf[:n], want) {
		return fmt.Errorf("got %d bytes back, want %d", n, len(want))
	}
	return nil
}

// startLegacyClient serves SOCKS5 on cfg.SOCKS5Listen like a release
// that predates server deny policies: every target rides the tunnel,
// whatever the server advertised. It reconnects until ctx ends.
func startLegacyClient(t *testing.T, ctx context.Context, cfg *config.ClientConfig) {
	t.Helper()
	serverPub, err := crypto.DecodePublicKey(cfg.ServerStaticKeyB64)
	if err != nil {
		t.Fatal(err)
	}
	kp, err := client.LoadStaticKey(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := client.BuildFallback(cfg.Servers, serverPub, nil)
	if err != nil {
		t.Fatal(err)
	}
	socks := proxy.NewSOCKS5(nil, nil)
	go func() { _ = socks.ListenAndServe(ctx, cfg.SOCKS5Listen) }()
	go func() {
		for ctx.Err() == nil {
			if conn, _, err := fb.Dial(ctx); err == nil {
				if est, err := session.HandshakeAsInitiator(conn, *kp, serverPub, nil); err == nil {
					sess := session.New(session.NewSecureChannel(conn, est), session.Options{Role: session.RoleClient})
					socks.SetSession(sess)
					_ = sess.Run()
				}
				_ = conn.Close()
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
}

// socksUDPSend sends one datagram to target through a SOCKS5 UDP
// ASSOCIATE that stays open until the test ends.
func socksUDPSend(t *testing.T, socks, target string, payload []byte) {
	t.Helper()
	if err := associateUDP(t, socks).send(target, payload); err != nil {
		t.Fatal(err)
	}
}

// TestExitDeniesDomains: an exit with deny_domains refuses matching
// targets for its own legacy clients and for those a bridge tunnels to
// it, logs who, where and why, and still serves every other target.
func TestExitDeniesDomains(t *testing.T) {
	logs := captureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "deny_domains: [\"preset:ru\"]\n", "")
	echo := echoServer(t, "127.0.0.1:0")
	_, port, _ := net.SplitHostPort(echo)
	user := crypto.EncodePublicKey(w.userKP.Public)[:12]

	direct, tunnelled := freePort(t), freePort(t)
	startLegacyClient(t, ctx, clientCfg(w.exitAddr, w.exitKP.Public, w.userKP, direct))
	startLegacyClient(t, ctx, clientCfg(w.bridgeAdr, w.exitKP.Public, w.userKP, tunnelled))

	for _, tc := range []struct {
		socks, via    string
		tcp, datagram []string // denied hosts
	}{
		{direct, "", []string{"test.ru", "sub.test.ru"}, []string{"udp.test.ru"}},
		{tunnelled, "tunnel-via-", []string{"bridged.test.ru"}, []string{"udp.bridged.test.ru"}},
	} {
		waitUntil(t, "allowed domain via "+tc.socks, 20*time.Second, func() error {
			return echoThrough(tc.socks, net.JoinHostPort("localhost", port), []byte("allowed"))
		})
		var targets []string
		for _, host := range tc.tcp {
			targets = append(targets, net.JoinHostPort(host, port))
			assertRefusedFast(t, tc.socks, targets[len(targets)-1])
		}
		for _, host := range tc.datagram {
			targets = append(targets, net.JoinHostPort(host, port))
			socksUDPSend(t, tc.socks, targets[len(targets)-1], []byte("query"))
		}
		for _, target := range targets {
			var rec map[string]any
			waitUntil(t, "denial log for "+target, 5*time.Second, func() (err error) {
				rec, err = logs.denial(target)
				return err
			})
			if rec["rule"] != "ru" || !strings.HasPrefix(fmt.Sprint(rec["user"]), user) ||
				!strings.HasPrefix(fmt.Sprint(rec["peer"]), tc.via) {
				t.Fatalf("denial record %v: want rule ru, user %s…, peer %s…", rec, user, tc.via)
			}
		}
	}
}

// TestServeRejectsBadDenyRules: a typo in the deny policy stops the
// server at startup instead of silently allowing everything, and so
// does a policy too long to advertise to clients.
func TestServeRejectsBadDenyRules(t *testing.T) {
	var networks []string
	for i := range 400 {
		networks = append(networks, fmt.Sprintf("%q", fmt.Sprintf("10.%d.%d.0/24", i/256, i%256)))
	}
	for policy, culprit := range map[string]string{
		`deny_domains: ["preset:nope"]`:                      "nope",
		`deny_cidrs: ["preset:nope"]`:                        "nope",
		`deny_cidrs: ["10.0.0.0/33"]`:                        "10.0.0.0/33",
		"deny_cidrs: [" + strings.Join(networks, ", ") + "]": "preset:",
	} {
		dir := t.TempDir()
		keyPath, _ := writeKey(t, dir, "server.key")
		auth := writeFile(t, filepath.Join(dir, "auth"), "")
		cfg := writeFile(t, filepath.Join(dir, "server.yaml"), fmt.Sprintf(`transports:
  - type: quic
    listen: %q
static_key_path: %q
authorized_keys_path: %q
%s
`, freePort(t), keyPath, auth, policy))

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := run(ctx, cfg, "", nil)
		cancel()
		key, _, _ := strings.Cut(policy, ":")
		if err == nil || !strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), culprit) {
			t.Errorf("%s: run = %v, want an error naming %s and %s", policy, err, key, culprit)
		}
	}
}

// TestExitDeniesNetworks: an exit with deny_cidrs refuses targets in
// those networks, given as an IP or as a name that resolves there,
// even with allow_private_targets on, for its own legacy clients and
// for those a bridge tunnels to it, and logs the matching network.
func TestExitDeniesNetworks(t *testing.T) {
	logs := captureLogs(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := newWorld(t, ctx, "deny_cidrs: [\"preset:ru\", \"127.0.0.1\", \"::1\"]\n", "")
	allowed := echoServer(t, "127.0.0.2:0") // loopback alias outside deny_cidrs
	user := crypto.EncodePublicKey(w.userKP.Public)[:12]
	ruleAddr := map[string]string{"127.0.0.1/32": "127.0.0.1", "::1/128": "::1"}

	direct, tunnelled := freePort(t), freePort(t)
	startLegacyClient(t, ctx, clientCfg(w.exitAddr, w.exitKP.Public, w.userKP, direct))
	startLegacyClient(t, ctx, clientCfg(w.bridgeAdr, w.exitKP.Public, w.userKP, tunnelled))

	// Records are looked up by host:port, so no port may serve twice: the
	// port freePort releases can come back to a later echo server.
	usedPorts := map[string]bool{}
	for _, tc := range []struct{ socks, via string }{{direct, ""}, {tunnelled, "tunnel-via-"}} {
		waitUntil(t, "allowed address via "+tc.socks, 20*time.Second, func() error {
			return echoThrough(tc.socks, allowed, []byte("allowed"))
		})
		// A live echo behind the denied address: a leak would answer.
		var tcpPort, udpPort string
		for tcpPort == "" || usedPorts[tcpPort] || usedPorts[udpPort] || tcpPort == udpPort {
			_, tcpPort, _ = net.SplitHostPort(echoServer(t, "127.0.0.1:0"))
			_, udpPort, _ = net.SplitHostPort(freePort(t))
		}
		usedPorts[tcpPort], usedPorts[udpPort] = true, true
		var targets []string
		for _, host := range []string{"127.0.0.1", "localhost"} {
			tcp, udp := net.JoinHostPort(host, tcpPort), net.JoinHostPort(host, udpPort)
			assertRefusedFast(t, tc.socks, tcp)
			socksUDPSend(t, tc.socks, udp, []byte("query"))
			targets = append(targets, tcp, udp)
		}
		for _, target := range targets {
			var rec, dst map[string]any
			waitUntil(t, "denial log for "+target, 5*time.Second, func() (err error) {
				rec, dst, err = logs.denialOf(target)
				return err
			})
			addr, known := ruleAddr[fmt.Sprint(rec["rule"])]
			if !known || !strings.HasPrefix(fmt.Sprint(rec["user"]), user) ||
				!strings.HasPrefix(fmt.Sprint(rec["peer"]), tc.via) {
				t.Fatalf("denial record %v: want a loopback rule, user %s…, peer %s…", rec, user, tc.via)
			}
			// Addresses stay out of the info line; a name stays in it.
			name := strings.HasPrefix(target, "localhost")
			if _, has := rec["addr"]; has || (rec["target"] == target) != name {
				t.Fatalf("denial record %v: want the target only if it is a name, and no address", rec)
			}
			if name && dst["addr"] != addr {
				t.Fatalf("debug record %v: want the resolved address %s", dst, addr)
			}
		}
	}
}
