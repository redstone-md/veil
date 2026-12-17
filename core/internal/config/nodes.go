package config

import "slices"

// ClientNode is one node of a client's directory: the panel lists the
// nodes of every group, and a client may connect through those of its
// user's groups. ID is the node's panel ID and Groups the names of the
// user's groups it is in. Group is the first of them, for apps older than
// v0.7.0, which read one group per node.
type ClientNode struct {
	ID     string   `yaml:"id"`
	Name   string   `yaml:"name"`
	Group  string   `yaml:"group"`
	Groups []string `yaml:"groups,omitempty" json:",omitempty"`
	// Country is the node's ISO 3166-1 alpha-2 code when the panel has one,
	// for clients to show where it is. Left out when empty, so directories
	// and links of nodes without a country encode as before.
	Country            string         `yaml:"country,omitempty" json:",omitempty"`
	ServerStaticKeyB64 string         `yaml:"server_static_key_b64"`
	Servers            []ClientServer `yaml:"servers"`
}

// InGroup reports whether n is in the group called name. A node from a
// link made before v0.7.0 names its one group in Group only.
func (n ClientNode) InGroup(name string) bool {
	return slices.Contains(n.Groups, name) || n.Group == name
}

// NodeList returns the nodes a client may connect through: Nodes when set,
// otherwise the top-level Servers and key as a single node.
func (c *ClientConfig) NodeList() []ClientNode {
	if len(c.Nodes) > 0 {
		return c.Nodes
	}
	return []ClientNode{{Servers: c.Servers, ServerStaticKeyB64: c.ServerStaticKeyB64}}
}
