package panelsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/redstone-md/veil/core/internal/config"
)

// Directory maps every group ID to the nodes of that group clients can
// connect through, each with Group set to that group's name. The panel
// lists each group's nodes in ID order, a node in several groups in each
// list, and leaves out groups without nodes.
type Directory map[string][]config.ClientNode

// Nodes returns the nodes of groups, group by group in the order given and
// each group's nodes in directory order. A node in several of the groups is
// listed once, where it first appears, with Groups naming each of them and
// Group the first. The list is never nil, so a user without nodes has the
// digest of an empty list (control.NodesDigest).
func (d Directory) Nodes(groups []string) []config.ClientNode {
	nodes := []config.ClientNode{}
	at := map[string]int{}
	for _, g := range groups {
		for _, n := range d[g] {
			if i, ok := at[n.ID]; ok {
				nodes[i].Groups = append(nodes[i].Groups, n.Group)
				continue
			}
			at[n.ID] = len(nodes)
			n.Groups = []string{n.Group}
			nodes = append(nodes, n)
		}
	}
	return nodes
}

// Digest identifies the directory: the hex of the first 8 bytes of SHA-256
// over its JSON encoding, whose group keys encoding/json sorts. A node sends
// back the digest of the directory it holds and gets a new one only when the
// panel's differs.
func (d Directory) Digest() string {
	b, _ := json.Marshal(d) // strings and plain structs cannot fail to marshal
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
