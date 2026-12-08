package config

import (
	"strings"
	"testing"
)

func testNodes() []ClientNode {
	return []ClientNode{
		{ID: "n1", Name: "de-1", Group: "Germany", ServerStaticKeyB64: "a2V5",
			Servers: []ClientServer{{Type: TransportReality, Addr: "de1.example:443", SNI: "example.com"}}},
		{ID: "n2", Name: "nl-1", Group: "Netherlands", ServerStaticKeyB64: "a2V5Mg==",
			Servers: []ClientServer{{Type: TransportQUIC, Addr: "nl1.example:18443"}}},
	}
}

func TestNodesDigestStable(t *testing.T) {
	a, b := testNodes(), testNodes()
	if NodesDigest(a) == "" || NodesDigest(a) != NodesDigest(b) {
		t.Fatalf("same nodes: %q vs %q", NodesDigest(a), NodesDigest(b))
	}
	if len(NodesDigest(a)) != 16 {
		t.Errorf("digest %q, want 16 hex digits", NodesDigest(a))
	}
	b[1].Servers[0].Addr = "nl1.example:18444"
	if NodesDigest(a) == NodesDigest(b) {
		t.Error("a changed addr kept the digest")
	}
}

// A directory decoded from JSON has its groups in random order; the digest
// must not depend on it, nor on the order of a group's nodes.
func TestDirectoryDigestIgnoresOrder(t *testing.T) {
	n := testNodes()
	x := map[string][]ClientNode{"g1": {n[0], n[1]}, "g2": nil}
	y := map[string][]ClientNode{"g2": {}, "g1": {n[1], n[0]}}
	if DirectoryDigest(x) == "" || DirectoryDigest(x) != DirectoryDigest(y) {
		t.Fatalf("reordered directory: %q vs %q", DirectoryDigest(x), DirectoryDigest(y))
	}
	if x["g1"][0].ID != "n1" {
		t.Error("DirectoryDigest reordered its argument")
	}
	if DirectoryDigest(map[string][]ClientNode{"g1": {n[0]}, "g2": {n[1]}}) == DirectoryDigest(x) {
		t.Error("a node moved between groups kept the digest")
	}
}

func TestNodeListFromOldConfig(t *testing.T) {
	old := &ClientConfig{
		Servers:            []ClientServer{{Type: TransportQUIC, Addr: "a:1"}},
		ServerStaticKeyB64: "a2V5",
	}
	got := old.NodeList()
	if len(got) != 1 || got[0].ServerStaticKeyB64 != "a2V5" || got[0].Servers[0].Addr != "a:1" {
		t.Fatalf("NodeList() = %+v", got)
	}
	multi := &ClientConfig{Nodes: testNodes()}
	if got := multi.NodeList(); len(got) != 2 || got[1].ID != "n2" {
		t.Fatalf("NodeList() = %+v", got)
	}
}

func TestValidateNodes(t *testing.T) {
	withKey := func(c ClientConfig) *ClientConfig { c.StaticKeyInlineB64 = "Y2xpZW50"; return &c }
	if err := withKey(ClientConfig{Nodes: testNodes()}).Validate(); err != nil {
		t.Fatalf("valid nodes: %v", err)
	}
	for name, tc := range map[string]struct {
		cfg  *ClientConfig
		want string
	}{
		"no key":     {withKey(ClientConfig{Nodes: []ClientNode{testNodes()[0], {Servers: testNodes()[1].Servers}}}), "nodes[1]"},
		"no servers": {withKey(ClientConfig{Nodes: []ClientNode{{ServerStaticKeyB64: "a2V5"}}}), "nodes[0]"},
		"no type":    {withKey(ClientConfig{Nodes: []ClientNode{{ServerStaticKeyB64: "a2V5", Servers: []ClientServer{{Addr: "a:1"}}}}}), "type"},
		"no addr":    {withKey(ClientConfig{Nodes: []ClientNode{{ServerStaticKeyB64: "a2V5", Servers: []ClientServer{{Type: TransportQUIC}}}}}), "addr"},
		"both":       {withKey(ClientConfig{Nodes: testNodes(), Servers: []ClientServer{{Type: TransportQUIC, Addr: "a:1"}}}), "use nodes or servers, not both"},
		"neither":    {withKey(ClientConfig{}), "servers"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() = %v, want %q", err, tc.want)
			}
		})
	}
}
