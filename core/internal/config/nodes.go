package config

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

// NodeList returns the nodes a client may connect through: Nodes when set,
// otherwise the top-level Servers and key as a single node.
func (c *ClientConfig) NodeList() []ClientNode {
	if len(c.Nodes) > 0 {
		return c.Nodes
	}
	return []ClientNode{{Servers: c.Servers, ServerStaticKeyB64: c.ServerStaticKeyB64}}
}

// NodesDigest identifies a list of nodes: the hex of the first 8 bytes of
// SHA-256 over its JSON encoding.
func NodesDigest(nodes []ClientNode) string {
	return digestJSON(nodes)
}

// DirectoryDigest identifies a node directory (group ID → nodes) whatever
// the order of its groups and of each group's nodes: it is the digest of the
// directory with every group's nodes sorted by ID and groups without nodes
// left out. The panel and its nodes both compute it with this function, so a
// node can send back the digest of the directory it holds and get a new one
// only when it changed. dir is not modified.
func DirectoryDigest(dir map[string][]ClientNode) string {
	canon := make(map[string][]ClientNode, len(dir))
	for group, nodes := range dir {
		if len(nodes) == 0 {
			continue
		}
		canon[group] = slices.SortedFunc(slices.Values(nodes), func(a, b ClientNode) int { return cmp.Compare(a.ID, b.ID) })
	}
	// encoding/json writes map keys sorted, so the groups need no sorting.
	return digestJSON(canon)
}

func digestJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil { // plain structs, slices and string maps always encode
		panic("config: digest: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}
