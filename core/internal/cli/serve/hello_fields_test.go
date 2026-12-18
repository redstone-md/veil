package serve

import (
	"context"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/users"
)

// helloWithCountry opens a session of a user whose one node has a country.
func helloWithCountry(t *testing.T) *sessionControl {
	t.Helper()
	s, u := newReplicaServer(t, users.Access{Groups: []string{"g1"}})
	s.directory.Update(map[string][]config.ClientNode{"g1": {{ID: "n1", Group: "G1", Country: "DE"}}}, "d1", nil)
	_, h := openSession(t, s, u, nil)
	return h
}

// A client that predates Country drops it when storing its nodes, so its
// digest is over the list without it; a hello with that digest must not
// carry the whole list every time (regression).
func TestHelloOfAClientWithoutCountryMatchesItsOwnDigest(t *testing.T) {
	h := helloWithCountry(t)
	stored := []config.ClientNode{{ID: "n1", Group: "G1", Groups: []string{"G1"}}}
	hello, err := h.Hello(context.Background(), control.HelloRequest{NodesDigest: control.NodesDigest(stored)})
	if err != nil {
		t.Fatal(err)
	}
	if hello.Nodes != nil || hello.NodesDigest != control.NodesDigest(stored) {
		t.Fatalf("hello = %+v, want no nodes and the old client's digest", hello)
	}
	fresh, err := h.Hello(context.Background(), control.HelloRequest{})
	if err != nil || len(fresh.Nodes) != 1 || fresh.Nodes[0].Country != "" {
		t.Fatalf("hello = %+v, %v; want the node without a country", fresh, err)
	}
}

// A client announcing the field gets each node's country, and its digest
// covers it.
func TestHelloGivesCountryToAClientAnnouncingIt(t *testing.T) {
	h := helloWithCountry(t)
	req := control.HelloRequest{Fields: []string{control.FieldCountry}}
	hello, err := h.Hello(context.Background(), req)
	if err != nil || len(hello.Nodes) != 1 || hello.Nodes[0].Country != "DE" {
		t.Fatalf("hello = %+v, %v; want n1 in DE", hello, err)
	}
	req.NodesDigest = control.NodesDigest(hello.Nodes)
	again, err := h.Hello(context.Background(), req)
	if err != nil || again.Nodes != nil {
		t.Fatalf("hello with the current digest = %+v, %v; want no nodes", again, err)
	}
}
