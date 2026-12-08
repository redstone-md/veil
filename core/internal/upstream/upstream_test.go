// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package upstream

import (
	"context"
	"encoding/base64"
	"net"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/session"
	"github.com/redstone-md/veil/core/internal/transport"
)

// exitDialer connects to an in-memory exit that answers the handshake and
// sends each device announced to devices.
type exitDialer struct {
	exit    *crypto.Keypair
	devices chan *session.Device
}

func (d *exitDialer) Dial(context.Context) (transport.Conn, transport.Backend, error) {
	conn, peer := net.Pipe()
	go func() {
		defer peer.Close()
		est, err := session.HandshakeAsResponder(peer, *d.exit, session.DenyPolicy{})
		if err != nil {
			d.devices <- nil
			return
		}
		d.devices <- est.Device
	}()
	return conn, transport.Backend{Label: "pipe"}, nil
}

func (*exitDialer) HoldBack(transport.Backend) {}
func (*exitDialer) Release()                   {}

func mustKeypair(t *testing.T) *crypto.Keypair {
	t.Helper()
	kp, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	return kp
}

// Every member of a bridge's pool announces the same device, one derived
// from the bridge's identity and its account key, so an exit that limits
// the account's devices admits the bridge in one slot.
func TestPoolAnnouncesTheBridgeAsOneDevice(t *testing.T) {
	exit, account := mustKeypair(t), mustKeypair(t)
	d := &exitDialer{exit: exit, devices: make(chan *session.Device, 2)}
	p, err := NewPool(PoolConfig{
		Name: "de-1",
		Client: &config.ClientConfig{
			Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "exit.example:443"}},
			ServerStaticKeyB64: crypto.EncodePublicKey(exit.Public),
			StaticKeyInlineB64: base64.StdEncoding.EncodeToString(account.Private),
		},
		Dialer:         d,
		DevicePlatform: "bridge-key",
		DeviceName:     "msk-1 · bridge",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := session.Device{ID: session.DeviceID("bridge-key", account.Public), Name: "msk-1 · bridge"}
	for range 2 {
		sess, _, err := p.connect(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		_ = sess.Close()
		if got := <-d.devices; got == nil || *got != want {
			t.Fatalf("the handshake announced %+v, want %+v", got, want)
		}
	}
}
