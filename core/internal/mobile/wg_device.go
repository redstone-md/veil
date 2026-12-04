// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"fmt"
	"sync"

	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/iobased"
	wgtun "golang.zx2c4.com/wireguard/tun"
)

// utunHeader is the room a utun packet needs in front of it for its
// 4-byte address family, which wireguard-go's darwin device fills in.
const utunHeader = 4

// wgDevice runs a wireguard-go TUN device as a tun2socks device, the
// way tun2socks's own core/device/tun does: an iobased endpoint reads
// and writes one packet at a time, offset bytes into its buffer, and
// the device uses those bytes for its own header.
//
// iobased reads from one goroutine and writes from another, so each
// direction reuses its own slices without a lock.
type wgDevice struct {
	*iobased.Endpoint
	tun       wgtun.Device
	tunClosed sync.Once
	offset    int

	rbufs  [][]byte
	rsizes []int
	wbufs  [][]byte
}

var _ device.Device = (*wgDevice)(nil)

func newWGDevice(tun wgtun.Device, offset int) (*wgDevice, error) {
	d := &wgDevice{
		tun:    tun,
		offset: offset,
		rbufs:  make([][]byte, 1),
		rsizes: make([]int, 1),
		wbufs:  make([][]byte, 1),
	}
	ep, err := iobased.New(d, MTU, offset)
	if err != nil {
		return nil, fmt.Errorf("create endpoint: %w", err)
	}
	d.Endpoint = ep
	return d, nil
}

// Read reads one packet into p after the offset and returns its size,
// header excluded.
func (d *wgDevice) Read(p []byte) (int, error) {
	d.rbufs[0] = p
	n, err := d.tun.Read(d.rbufs, d.rsizes, d.offset)
	if n == 0 {
		return 0, err
	}
	return d.rsizes[0], err
}

// Write writes the packet that starts offset bytes into p.
func (d *wgDevice) Write(p []byte) (int, error) {
	d.wbufs[0] = p
	if _, err := d.tun.Write(d.wbufs, d.offset); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (d *wgDevice) Name() string {
	name, _ := d.tun.Name()
	return name
}

func (d *wgDevice) Type() string { return "wireguard" }

// stop closes the TUN, which wakes a parked Read, and waits until the
// endpoint's reader and writer have returned. FDPipe.Close calls it
// before the stack's Wait, which waits for them while holding the
// stack's lock, which a packet the reader is still delivering needs.
func (d *wgDevice) stop() {
	d.closeTUN()
	d.Endpoint.Wait()
}

// Close closes the TUN, which wakes a parked Read, then the endpoint.
func (d *wgDevice) Close() {
	defer d.Endpoint.Close()
	d.closeTUN()
}

func (d *wgDevice) closeTUN() {
	d.tunClosed.Do(func() { _ = d.tun.Close() })
}
