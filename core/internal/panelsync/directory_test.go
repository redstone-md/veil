package panelsync

import (
	"slices"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
)

func TestDirectoryNodesFollowGroupOrder(t *testing.T) {
	dir := Directory{
		"g1": {{ID: "a"}, {ID: "b"}},
		"g2": {{ID: "c"}},
	}
	ids := func(nodes []config.ClientNode) []string {
		out := []string{}
		for _, n := range nodes {
			out = append(out, n.ID)
		}
		return out
	}
	if got := ids(dir.Nodes([]string{"g2", "missing", "g1"})); !slices.Equal(got, []string{"c", "a", "b"}) {
		t.Errorf("Nodes = %v, want [c a b]", got)
	}
	if got := dir.Nodes(nil); got == nil || len(got) != 0 {
		t.Errorf("Nodes(nil) = %#v, want an empty, non-nil list", got)
	}
}

func TestDirectoryDigestFollowsContent(t *testing.T) {
	a := Directory{"g1": {{ID: "a"}}, "g2": {{ID: "b"}}}
	if a.Digest() != (Directory{"g2": {{ID: "b"}}, "g1": {{ID: "a"}}}).Digest() {
		t.Error("the same directory gave two digests")
	}
	if a.Digest() == (Directory{"g1": {{ID: "a"}, {ID: "b"}}}).Digest() {
		t.Error("a node moved between groups kept the digest")
	}
}
