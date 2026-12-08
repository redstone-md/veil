// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// helloInterval is how often a session that stays up asks its node again
// for its state, directory and load; the first hello follows each
// handshake. A session the device limit holds asks every
// limitedHelloInterval, so it learns soon when a slot is free.
const (
	helloInterval        = 30 * time.Minute
	limitedHelloInterval = 30 * time.Second
)

// helloTimeout bounds one hello. A node from before control streams may
// leave it unanswered.
const helloTimeout = 15 * time.Second

// ErrNotConnected: there is no session to send a control request over.
var ErrNotConnected = errors.New("not connected")

// SetDevice names the device each handshake announces: platformID is the
// platform's own identifier, which never leaves the client (the ID sent is
// session.DeviceID of it and the user's key), and name is shown in the
// user's device list. Without it the client announces no device. Call
// before Run.
func (c *Client) SetDevice(platformID, name string) {
	c.devicePlatform, c.deviceName = platformID, name
}

// deviceFor returns the device to announce for the user key userPub, nil
// when SetDevice was not called.
func (c *Client) deviceFor(userPub []byte) *session.Device {
	if c.devicePlatform == "" {
		return nil
	}
	return &session.Device{ID: session.DeviceID(c.devicePlatform, userPub), Name: c.deviceName}
}

// Devices lists the devices of the user, as the connected node knows them.
func (c *Client) Devices(ctx context.Context) ([]control.DeviceInfo, error) {
	sess := c.Session()
	if sess == nil {
		return nil, ErrNotConnected
	}
	return controlOver(sess).Devices(ctx)
}

// RemoveDevice frees the slot of the user's device id. Removing this
// device signs it out: its session ends, maybe before the node's answer
// is out, which counts as done, and the client stops (Run returns nil)
// rather than reconnect and take the slot again. Removing another device
// from a session the device limit kept to managing devices replaces that
// session at once, so the next handshake is admitted.
func (c *Client) RemoveDevice(ctx context.Context, id string) error {
	sess := c.Session()
	if sess == nil {
		return ErrNotConnected
	}
	own := c.isOwnDevice(id)
	err := controlOver(sess).RemoveDevice(ctx, id)
	// Removing this device ends the session before the answer arrives.
	cutOff := own && errors.Is(err, control.ErrNoAnswer) && ctx.Err() == nil
	if err != nil && !cutOff {
		return err
	}
	if own {
		c.removed.Store(true)
	}
	if own || c.limited.Load() {
		c.wakeLoop()
	}
	return nil
}

// wakeLoop has the reconnect loop replace the session at once: this device
// was removed, or a device slot is free for a limited session.
func (c *Client) wakeLoop() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// woken reports, and clears, a pending wake of the reconnect loop.
func (c *Client) woken() bool {
	select {
	case <-c.wake:
		return true
	default:
		return false
	}
}

func (c *Client) isOwnDevice(id string) bool {
	d := c.device.Load()
	return d != nil && strings.EqualFold(id, d.HexID())
}

// controlOver issues control requests over sess.
func controlOver(sess *session.Session) *control.Client {
	return &control.Client{Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
		return sess.OpenStreamWithType(ctx, frame.ControlTarget, frame.StreamTypeControl)
	}}
}

// startHello runs helloLoop over sess, a session with nd's server, for
// picker; stop ends it and waits for it, so no hello outlives its session.
// stop may be called more than once.
func (c *Client) startHello(ctx context.Context, sess *session.Session, nd *nodeDialer, picker *NodePicker) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.helloLoop(ctx, sess, nd, picker)
	}()
	return sync.OnceFunc(func() {
		cancel()
		<-done
	})
}

// helloLoop says hello over sess now and then every helloInterval, or
// limitedHelloInterval while the session is limited, until ctx ends.
func (c *Client) helloLoop(ctx context.Context, sess *session.Session, nd *nodeDialer, picker *NodePicker) {
	for {
		c.hello(ctx, sess, nd, picker)
		wait := helloInterval
		if c.limited.Load() {
			wait = limitedHelloInterval
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return
		}
	}
}

// hello sends the digest of the client's node list over sess, a session
// with nd's server, and gives the answer's directory (takeNodes) and load
// to picker, which the next move between nodes uses. A node that cannot
// answer (one from before control streams) changes nothing.
func (c *Client) hello(ctx context.Context, sess *session.Session, nd *nodeDialer, picker *NodePicker) {
	ctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	sent := c.nodesDigest()
	h, err := controlOver(sess).Hello(ctx, sent)
	if err != nil {
		c.logger.Debug("hello unanswered", "err", err)
		return
	}
	switch {
	case h.State == control.StateLimited && !c.limited.Swap(true):
		c.logger.Warn("device limit reached: this session can only manage devices")
		c.emit(Event{Type: EventDeviceLimit})
	case h.State == control.StateFull && c.limited.Load():
		// A slot was freed elsewhere: a new session takes it.
		c.wakeLoop()
	}
	if h.NodesDigest != sent {
		c.takeNodes(picker, nd, h.Nodes)
	} else {
		// The node lists the nodes the client has, maybe again: the
		// user is back in their groups.
		c.checkNodes()
	}
	picker.SetLoad(h.Load)
}

// takeNodes makes nodes, sent by nd's server, the client's directory:
// picker's, kept while it still has the current node, and the config's in
// place of its servers, which goes to the host as a new link. An empty list
// changes nothing but says so: the client keeps its nodes to reconnect
// through, and the host keeps its link. A profile whose key is in a file
// keeps its own nodes too: no link can carry the key, so its host could not
// learn new ones. So does a session through a bridge, whose nodes, which
// leave out the bridge's server, the client would dial around it; an exit
// behind an older relay bridge answers as the bridge's account.
func (c *Client) takeNodes(picker *NodePicker, nd *nodeDialer, nodes []config.ClientNode) {
	switch {
	case len(nodes) == 0:
		c.logger.Warn("the subscription has no nodes")
		c.noNodes(true)
		return
	case c.cfg.StaticKeyInlineB64 == "":
		c.logger.Debug("the subscription's nodes differ; the profile's key is in a file, so it keeps its own", "nodes", len(nodes))
	case !slices.ContainsFunc(nodes, nd.serves):
		c.logger.Debug("the subscription's nodes leave out the server connected to, a bridge; the profile keeps its own", "nodes", len(nodes))
	default:
		picker.SetNodes(nodes)
		c.noteChoice(nodes)
		if link, err := c.storeNodes(nodes); err != nil {
			c.logger.Warn("node directory: encode link", "err", err)
		} else {
			c.logger.Info("node directory updated", "nodes", len(nodes))
			c.emit(Event{Type: EventProfileUpdate, Message: link})
		}
	}
	c.checkNodes()
}

// checkNodes reports whether the client's nodes hold one to connect to
// (noNodes).
func (c *Client) checkNodes() {
	c.noNodes(len(c.choice.of(c.nodeList())) == 0)
}

// storeNodes puts nodes in the config in place of its servers and
// returns the profile's link with them.
func (c *Client) storeNodes(nodes []config.ClientNode) (string, error) {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	c.cfg.Nodes, c.cfg.Servers, c.cfg.ServerStaticKeyB64 = nodes, nil, ""
	return sharelink.Encode(c.cfg)
}

// nodeList returns the config's nodes (config.ClientConfig.NodeList).
func (c *Client) nodeList() []config.ClientNode {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	return c.cfg.NodeList()
}

// nodesDigest identifies the client's node list for hello.
func (c *Client) nodesDigest() string {
	return control.NodesDigest(c.nodeList())
}
