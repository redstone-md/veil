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

// A node in two of the user's groups is listed once, naming both; one of
// its groups the user is not in is left out of its Groups.
func TestDirectoryNodesListsASharedNodeOnce(t *testing.T) {
	dir := Directory{
		"g1": {{ID: "a", Group: "One"}, {ID: "b", Group: "One"}},
		"g2": {{ID: "b", Group: "Two"}},
		"g3": {{ID: "b", Group: "Three"}},
	}
	got := dir.Nodes([]string{"g2", "g1"})
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "a" {
		t.Fatalf("Nodes = %+v, want b then a", got)
	}
	if b := got[0]; b.Group != "Two" || !slices.Equal(b.Groups, []string{"Two", "One"}) {
		t.Errorf("shared node = %+v, want Group Two, Groups [Two One]", b)
	}
	if len(dir["g1"][1].Groups) != 0 {
		t.Error("Nodes changed the directory's own entries")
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
