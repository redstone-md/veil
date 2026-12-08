// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package client

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/control"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// helloInterval is how often a session that stays up asks its node again
// for its state, directory and load; the first hello follows each
// handshake.
const helloInterval = 30 * time.Minute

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
// device ends its session, maybe before the node's answer is out, which
// counts as done. A session the device limit kept to managing devices is
// replaced at once, so the next handshake is admitted.
func (c *Client) RemoveDevice(ctx context.Context, id string) error {
	sess := c.Session()
	if sess == nil {
		return ErrNotConnected
	}
	err := controlOver(sess).RemoveDevice(ctx, id)
	if err != nil && !(c.isOwnDevice(id) && errors.Is(err, control.ErrNoAnswer) && ctx.Err() == nil) {
		return err
	}
	if c.limited.Load() {
		select {
		case c.readmit <- struct{}{}:
		default:
		}
	}
	return nil
}

// readmitted reports, and clears, a pending request to reconnect at once.
func (c *Client) readmitted() bool {
	select {
	case <-c.readmit:
		return true
	default:
		return false
	}
}

func (c *Client) isOwnDevice(id string) bool {
	d := c.device.Load()
	return d != nil && strings.EqualFold(id, hex.EncodeToString(d.ID[:]))
}

// controlOver issues control requests over sess.
func controlOver(sess *session.Session) *control.Client {
	return &control.Client{Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
		return sess.OpenStreamWithType(ctx, frame.ControlTarget, frame.StreamTypeControl)
	}}
}

// startHello runs helloLoop over sess; stop ends it and waits for it, so
// no hello outlives its session.
func (c *Client) startHello(ctx context.Context, sess *session.Session) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.helloLoop(ctx, sess)
	}()
	return func() {
		cancel()
		<-done
	}
}

// helloLoop says hello over sess now and every helloInterval until ctx
// ends.
func (c *Client) helloLoop(ctx context.Context, sess *session.Session) {
	tick := time.NewTicker(helloInterval)
	defer tick.Stop()
	for {
		c.hello(ctx, sess)
		select {
		case <-tick.C:
		case <-ctx.Done():
			return
		}
	}
}

// hello sends the digest of the client's node list and applies the
// answer. A node that cannot answer (one from before control streams)
// changes nothing.
func (c *Client) hello(ctx context.Context, sess *session.Session) {
	ctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	sent := c.nodesDigest()
	h, err := controlOver(sess).Hello(ctx, sent)
	if err != nil {
		c.logger.Debug("hello unanswered", "err", err)
		return
	}
	if h.State == control.StateLimited && !c.limited.Swap(true) {
		c.logger.Warn("device limit reached: this session can only manage devices")
		c.emit(Event{Type: EventDeviceLimit})
	}
	if h.NodesDigest != sent {
		c.takeNodes(h.Nodes)
	}
	c.SetLoad(h.Load)
}

// takeNodes makes nodes the client's directory. A list with nodes
// replaces the config's servers and goes to the host as a new link; an
// empty one leaves the config, so the host keeps its link, and the client
// waits for the directory to change.
func (c *Client) takeNodes(nodes []config.ClientNode) {
	c.SetNodes(nodes)
	if len(nodes) == 0 {
		c.logger.Warn("the subscription has no nodes")
		c.noNodes(true)
		return
	}
	c.cfgMu.Lock()
	c.cfg.Nodes, c.cfg.Servers, c.cfg.ServerStaticKeyB64 = nodes, nil, ""
	link, err := sharelink.Encode(c.cfg)
	c.cfgMu.Unlock()
	c.noNodes(false)
	if err != nil {
		c.logger.Warn("node directory: encode link", "err", err)
		return
	}
	c.logger.Info("node directory updated", "nodes", len(nodes))
	c.emit(Event{Type: EventProfileUpdate, Message: link})
}

// nodeList returns the config's nodes (config.ClientConfig.NodeList).
func (c *Client) nodeList() []config.ClientNode {
	c.cfgMu.Lock()
	defer c.cfgMu.Unlock()
	return c.cfg.NodeList()
}

// nodesDigest identifies the client's node list for hello.
func (c *Client) nodesDigest() string {
	return config.NodesDigest(c.nodeList())
}
