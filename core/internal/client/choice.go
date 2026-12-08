// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"fmt"
	"slices"

	"github.com/redstone-md/veil/core/internal/config"
)

// NodeChoice is which nodes a client connects through and over what: the
// node pinned by ID, else the nodes of Group ("" = Auto, every node), each
// over its endpoints of Transport only ("" = all of them). The directory
// itself stays whole, so a choice applies to whatever directory the client
// starts with or the panel sends next, and either reads it as Auto when it
// lacks the group or node.
type NodeChoice struct {
	Group     string
	Node      string
	Transport config.TransportType
}

// Check reports whether ch fits the directory nodes: some node it chooses
// (in, so a group or node they lack reads as Auto) must have a Transport
// endpoint.
func (ch NodeChoice) Check(nodes []config.ClientNode) error {
	if ch.Transport == "" || len(ch.of(nodes)) > 0 {
		return nil
	}
	if len(nodes) == 1 {
		return fmt.Errorf("this server has no %q endpoint", ch.Transport)
	}
	return fmt.Errorf("no chosen server has a %q endpoint", ch.Transport)
}

// in returns the choice that applies to the directory nodes: ch, or Auto
// over ch's transport when the pinned node or chosen group is gone from
// it.
func (ch NodeChoice) in(nodes []config.ClientNode) NodeChoice {
	if ch.Node == "" && ch.Group == "" || slices.ContainsFunc(nodes, ch.picks) {
		return ch
	}
	return NodeChoice{Transport: ch.Transport}
}

// of returns the chosen nodes of the directory nodes (in), each keeping
// only its Transport endpoints; a node without one is left out.
func (ch NodeChoice) of(nodes []config.ClientNode) []config.ClientNode {
	ch = ch.in(nodes)
	var out []config.ClientNode
	for _, n := range nodes {
		if !ch.picks(n) {
			continue
		}
		if ch.Transport != "" {
			n.Servers = slices.DeleteFunc(slices.Clone(n.Servers), func(s config.ClientServer) bool { return s.Type != ch.Transport })
			if len(n.Servers) == 0 {
				continue
			}
		}
		out = append(out, n)
	}
	return out
}

// picks reports whether n is the pinned node or, with none pinned, one of
// the chosen group.
func (ch NodeChoice) picks(n config.ClientNode) bool {
	switch {
	case ch.Node != "":
		return n.ID == ch.Node
	case ch.Group != "":
		return n.InGroup(ch.Group)
	}
	return true
}
