package panel

import (
	"cmp"
	"context"
	"net"
	"slices"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/panel/store"
	"github.com/redstone-md/veil/core/internal/panelsync"
)

// nodeEntry describes how clients reach n, from what n reported about itself,
// as a member of the group called groupName. A transport listening on a
// wildcard host is reached at the node's PublicHost, or else at the address
// it polled from when that address is public; Reality hellos rotate between
// browsers. It is false when no client should connect: n has not reported,
// has no static key, drains, has reached its traffic cap at now, or has no
// transport a client could dial. The node's country, when set, goes along
// for clients to show.
func nodeEntry(n store.Node, groupName string, now time.Time) (config.ClientNode, bool) {
	if n.Info == nil || n.Info.StaticPubkeyB64 == "" || n.Info.Draining || n.CapReached(now) {
		return config.ClientNode{}, false
	}
	fallback := n.Info.PublicHost
	if fallback == "" {
		fallback = publicHostOf(n.RemoteAddr)
	}
	entry := config.ClientNode{ID: n.ID, Name: n.Name, Group: groupName, Country: n.Details.Country,
		ServerStaticKeyB64: n.Info.StaticPubkeyB64}
	for _, t := range n.Info.Transports {
		addr := t.Addr
		if !reachable(addr) {
			_, port, err := net.SplitHostPort(addr)
			if err != nil || fallback == "" {
				continue
			}
			addr = net.JoinHostPort(fallback, port)
		}
		cs := config.ClientServer{Type: config.TransportType(t.Type), Addr: addr, SNI: t.SNI, Path: t.Path}
		if cs.Type == config.TransportReality {
			cs.Fingerprint = "rotate"
		}
		entry.Servers = append(entry.Servers, cs)
	}
	return entry, len(entry.Servers) > 0
}

// directory lists, for every group, the nodes of that group clients can
// connect through, in ID order; a node in several groups is in each list.
// Groups without such nodes are left out.
func (p *Panel) directory(ctx context.Context) (panelsync.Directory, error) {
	groups, err := p.Store.ListGroups(ctx, store.AllWorkspaces())
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(groups))
	for _, g := range groups {
		names[g.ID] = g.Name
	}
	nodes, err := p.Store.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	dir, now := panelsync.Directory{}, p.now()
	for _, n := range nodes {
		for _, id := range n.GroupIDs {
			if entry, ok := nodeEntry(n, names[id], now); ok {
				dir[id] = append(dir[id], entry)
			}
		}
	}
	for _, entries := range dir {
		slices.SortFunc(entries, func(a, b config.ClientNode) int { return cmp.Compare(a.ID, b.ID) })
	}
	return dir, nil
}

// publicHostOf returns the host of a poll's source address, or "" when it is
// loopback, private or link-local. Such an address is what the panel sees
// behind Docker NAT or beside the node, and clients could not dial it.
func publicHostOf(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return ""
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
		return ""
	}
	return host
}

// reachable reports whether a client could dial addr: it names a host,
// not a wildcard listen such as ":443" or "0.0.0.0:443".
func reachable(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsUnspecified()
}
