package nodesync

import (
	"sync"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// Directory is a node's copy of its panel's node directory and of every
// node's load, kept for answering clients' hello requests. It is empty until
// the first poll answers.
type Directory struct {
	mu     sync.RWMutex
	digest string // "" until the panel sent a directory
	dir    panelsync.Directory
	load   map[string]int
}

// Digest returns the digest of the directory held, "" if none.
func (d *Directory) Digest() string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.digest
}

// Update applies a poll answer: dir replaces the directory when digest
// differs from the one held (a nil dir then is an empty directory, which the
// wire format leaves out), and load replaces the load.
func (d *Directory) Update(dir panelsync.Directory, digest string, load map[string]int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if digest != d.digest {
		d.dir, d.digest = dir, digest
	}
	d.load = load
}

// Nodes returns the nodes of groups (panelsync.Directory.Nodes); ok is false
// while no directory is held.
func (d *Directory) Nodes(groups []string) (nodes []config.ClientNode, ok bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.digest == "" {
		return nil, false
	}
	return d.dir.Nodes(groups), true
}

// Load returns the live sessions of nodes, by node ID, leaving out the
// nodes whose load is unknown.
func (d *Directory) Load(nodes []config.ClientNode) map[string]int {
	d.mu.RLock()
	defer d.mu.RUnlock()
	load := make(map[string]int, len(nodes))
	for _, n := range nodes {
		if l, ok := d.load[n.ID]; ok {
			load[n.ID] = l
		}
	}
	return load
}
