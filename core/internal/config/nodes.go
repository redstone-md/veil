package config

// NodeList returns the nodes a client may connect through: Nodes when set,
// otherwise the top-level Servers and key as a single node.
func (c *ClientConfig) NodeList() []ClientNode {
	if len(c.Nodes) > 0 {
		return c.Nodes
	}
	return []ClientNode{{Servers: c.Servers, ServerStaticKeyB64: c.ServerStaticKeyB64}}
}
