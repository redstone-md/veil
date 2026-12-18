package serve

import (
	"context"
	"net"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/nodectl"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// freeUDP returns a loopback UDP address nothing listens on.
func freeUDP(t *testing.T) string {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := c.LocalAddr().String()
	_ = c.Close()
	return addr
}

// bound reports whether something listens on the UDP address. It binds
// the address for a moment, so call it only for an address the server
// holds or has let go, never while the server may be binding it.
func bound(addr string) bool {
	c, err := net.ListenPacket("udp", addr)
	if err != nil {
		return true
	}
	_ = c.Close()
	return false
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func quicProfile(rev int64, listen string) *panelsync.Profile {
	return &panelsync.Profile{ID: "prof-1", Revision: rev, Settings: nodeprofile.Settings{
		Transports: []nodeprofile.Transport{{Type: "quic", Listen: listen}},
	}}
}

// A new profile rebinds the listeners in the running server; one whose
// listeners cannot bind is reported failed and the YAML's bind again.
func TestProfileRebindsListenersAndFallsBackToYAML(t *testing.T) {
	yamlAddr, profAddr, busyAddr := freeUDP(t), freeUDP(t), freeUDP(t)
	base := &config.ServerConfig{
		Transports:    []config.ServerTransport{{Type: config.TransportQUIC, Listen: yamlAddr}},
		StaticKeyPath: "/k", UserDBPath: "/db",
	}
	ctl, err := nodectl.Open(filepath.Join(t.TempDir(), stateFile), base)
	if err != nil {
		t.Fatal(err)
	}
	srv := &server{current: new(atomic.Pointer[config.ServerConfig]), draining: ctl.Draining}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.listen(ctx, base, ctl, binder{staticPub: make([]byte, 32)}) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	serving := func(addr string) func() bool {
		return func() bool {
			cfg := srv.current.Load()
			return cfg != nil && cfg.Transports[0].Listen == addr
		}
	}
	eventually(t, "the YAML listener binds", serving(yamlAddr))
	if !bound(yamlAddr) {
		t.Fatal("the YAML listener is not bound")
	}

	ctl.SetProfile(quicProfile(1, profAddr))
	eventually(t, "the profile listener replaces the YAML one", serving(profAddr))
	if !bound(profAddr) || bound(yamlAddr) {
		t.Fatal("the profile listener did not replace the YAML one")
	}
	eventually(t, "the profile is reported applied", func() bool { return ctl.Status().Revision == 1 })
	if got := srv.current.Load().Transports[0].Listen; got != profAddr {
		t.Fatalf("advertised listen = %s, want %s", got, profAddr)
	}

	busy, err := net.ListenPacket("udp", busyAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	ctl.SetProfile(quicProfile(2, busyAddr))
	eventually(t, "the failed profile is reported", func() bool { return ctl.Status().Error != "" })
	eventually(t, "the YAML listener binds again", serving(yamlAddr))
	if !bound(yamlAddr) || bound(profAddr) {
		t.Fatal("the YAML listener did not replace the profile one")
	}
	if st := ctl.Status(); st.Revision != 2 {
		t.Fatalf("status = %+v, want revision 2 failed", st)
	}
}
