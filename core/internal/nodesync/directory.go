package nodesync

import (
	"maps"
	"sync"

	"github.com/redstone-md/veil/core/internal/config"
)

// Directory is a node's copy of its panel's node directory (group ID →
// nodes) and of every node's load, kept for answering clients' hello
// requests. It is empty until the first poll answers.
type Directory struct {
	mu     sync.RWMutex
	digest string // "" until the panel sent a directory
	groups map[string][]config.ClientNode
	load   map[string]int
}

// Digest returns the digest of the directory held, "" if none.
func (d *Directory) Digest() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.digest
}

// Update applies a poll answer: groups replaces the directory when digest
// differs from the one held (a nil groups then is an empty directory, which
// the wire format leaves out), and load replaces the load.
func (d *Directory) Update(groups map[string][]config.ClientNode, digest string, load map[string]int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if digest != d.digest {
		d.groups, d.digest = groups, digest
	}
	d.load = load
}

// Nodes returns the nodes of groups, group by group in the order given and
// each group's nodes in directory order; ok is false while no directory is
// held. With a directory the list is never nil, so an empty one has the
// digest of an empty JSON array.
func (d *Directory) Nodes(groups []string) (nodes []config.ClientNode, ok bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.digest == "" {
		return nil, false
	}
	nodes = []config.ClientNode{}
	for _, g := range groups {
		nodes = append(nodes, d.groups[g]...)
	}
	return nodes, true
}

// Load returns a copy of the live sessions of every node.
func (d *Directory) Load() map[string]int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return maps.Clone(d.load)
}
