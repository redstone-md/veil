package panelsync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/redstone-md/veil/core/internal/config"
)

// Directory maps every group ID to the nodes of that group clients can
// connect through. The panel lists each group's nodes in ID order and leaves
// out groups without nodes.
type Directory map[string][]config.ClientNode

// Nodes returns the nodes of groups, group by group in the order given and
// each group's nodes in directory order. The list is never nil, so a user
// without nodes has the digest of an empty list (control.NodesDigest).
func (d Directory) Nodes(groups []string) []config.ClientNode {
	nodes := []config.ClientNode{}
	for _, g := range groups {
		nodes = append(nodes, d[g]...)
	}
	return nodes
}

// Digest identifies the directory: the hex of the first 8 bytes of SHA-256
// over its JSON encoding, whose group keys encoding/json sorts. A node sends
// back the digest of the directory it holds and gets a new one only when the
// panel's differs.
func (d Directory) Digest() string {
	b, err := json.Marshal(d)
	if err != nil { // a map of plain structs always encodes
		panic("panelsync: directory digest: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
