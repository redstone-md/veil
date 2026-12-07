package config

import "testing"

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
