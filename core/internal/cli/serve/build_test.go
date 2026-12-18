package serve

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/nodeprofile"
)

// probeRequest is what a prober sends: not a Reality ClientHello, so it
// is spliced to the target.
const probeRequest = "GET / HTTP/1.0\r\n\r\n"

// Reality splices the probes of a profile's listener to public addresses
// only, whatever its target name resolves to by then; a YAML listener
// splices where the node's operator points it, the node itself included.
func TestProfileRealityTargetIsPublicOnly(t *testing.T) {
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
	target := net.JoinHostPort("localhost", port)

	base := &config.ServerConfig{
		Transports:    []config.ServerTransport{{Type: config.TransportReality, Listen: freePort(t), TargetSNI: "www.example.com", TargetAddr: target}},
		StaticKeyPath: "/k", UserDBPath: "/db",
	}
	prof, err := nodeprofile.Apply(base, nodeprofile.Settings{Transports: []nodeprofile.Transport{
		{Type: "reality", Listen: freePort(t), TargetSNI: "www.example.com", TargetAddr: target},
	}})
	if err != nil {
		t.Fatal(err)
	}
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		t    config.ServerTransport
		want string
	}{
		"yaml":    {base.Transports[0], "node-local secret"},
		"profile": {prof.Transports[0], ""},
	} {
		t.Run(name, func(t *testing.T) {
			ln, err := buildListener(tc.t, kp.Public, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			probe, err := net.Dial("tcp", tc.t.Listen)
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
			if string(got) != tc.want {
				t.Fatalf("the probe read %q, want %q", got, tc.want)
			}
		})
	}
}
