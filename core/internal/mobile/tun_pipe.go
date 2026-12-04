// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package mobile bridges an OS-supplied packet tunnel to the Veil
// session.
//
//   - FDPipe — Android and iOS. The host hands us its TUN file
//     descriptor: the one VpnService.Builder.establish returns, or the
//     utun socket behind NEPacketTunnelProvider (found the way
//     WireGuard for iOS does). We build a tun2socks gVisor netstack on
//     it that reads and writes the fd itself and dials each TCP/UDP
//     flow it lifts off the TUN on the live session, or direct when
//     the client's rules match it. tun2socks's engine package is not
//     used: it exits the process on a start error and replaces the log
//     tun2socks writes to.
//
//   - WintunPipe — the Windows desktop, over a Wintun adapter
//     (wintun_windows.go, callback_pipe_windows.go).
//
// Engine constraints: tun2socks's tunnel and log packages keep state
// in process-wide singletons (`tunnel.T()` and its logger are global).
// Every pipe builds its own stack but shares the global `tunnel.T()`
// dialer hookup. We mirror that with a package-level flag so two
// pipes cannot coexist. The clients only ever run one tunnel per
// process, so the constraint is not a usability limitation.

package mobile

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/tunnel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/redstone-md/veil/core/internal/client"
)

// MTU is the MTU of the TUN every mobile host opens and of the
// netstack on it. VpnService.Builder (VeilVpnService.kt) and
// NEPacketTunnelNetworkSettings (PacketTunnelProvider.swift) set the
// same value: a netstack expecting larger packets would send the TUN
// segments it cannot carry.
const MTU = 1380

// pipeActive guards the per-process tun2socks state. Only one pipe
// may run at a time.
var pipeActive atomic.Bool

// FDPipe owns a TUN file descriptor and runs a tun2socks netstack
// between it and the Veil session.
type FDPipe struct {
	dev    *closeOnceDevice
	stk    *stack.Stack
	logger *slog.Logger

	closed atomic.Bool
	done   chan struct{} // closed by Close; stops logThroughput
	wg     sync.WaitGroup
}

// AttachFD starts a tun2socks netstack on fd. On Android the pipe owns
// fd on success and closes it on Close; on error fd stays the
// caller's. On Apple platforms fd is the packet tunnel's utun socket
// and always stays the caller's: the pipe works on a duplicate.
//
// The pipe opens a session stream for every new TCP / UDP flow
// tun2socks lifts off the TUN, except those the client's router sends
// direct (outbound.Router.DialTUN): its direct rules and the rules its
// server requires. The client's direct dialer must keep its sockets
// out of this TUN (see DefaultDirectDial).
// Returns an error if another pipe is already running in this process.
func AttachFD(fd int, cli *client.Client, logger *slog.Logger) (*FDPipe, error) {
	if fd < 0 {
		return nil, errors.New("mobile: invalid tun fd")
	}
	if err := checkOpenFD(fd); err != nil {
		return nil, fmt.Errorf("mobile: tun fd %d: %w", fd, err)
	}
	if cli == nil {
		return nil, errors.New("mobile: nil client")
	}
	if logger == nil {
		logger = slog.Default()
	}
	if !pipeActive.CompareAndSwap(false, true) {
		return nil, errors.New("mobile: another tun2socks pipe is already running in this process")
	}

	logger.Info("mobile: starting tun2socks on the tun fd", "tun_fd", fd)
	dev, err := openTUN(fd)
	if err != nil {
		pipeActive.Store(false)
		return nil, fmt.Errorf("mobile: open tun fd: %w", err)
	}
	pipe, err := attachDevice(dev, cli, logger)
	if err != nil && openTUNDuplicates {
		dev.Close()
	}
	return pipe, err
}

// attachDevice runs the netstack on dev for AttachFD, which holds the
// pipe slot. On error dev is left open.
func attachDevice(dev device.Device, cli *client.Client, logger *slog.Logger) (*FDPipe, error) {
	if logger == nil {
		logger = slog.Default()
	}
	useEngineLogger(logger)
	tunnel.T().SetDialer(newSessionDialer(cli))
	once := &closeOnceDevice{Device: dev}
	stk, err := core.CreateStack(&core.Config{
		LinkEndpoint:     once,
		TransportHandler: tunnel.T(),
	})
	if err != nil {
		pipeActive.Store(false)
		return nil, fmt.Errorf("mobile: create stack: %w", err)
	}
	p := &FDPipe{dev: once, stk: stk, logger: logger, done: make(chan struct{})}
	p.wg.Add(1)
	go p.logThroughput()
	return p, nil
}

// closeOnceDevice closes its device once however often Close is
// called. The stack closes its link endpoint when Wait removes the
// NIC, and a second close of an fd can close a number the process has
// since reused (Android's fdsan aborts the app for that).
type closeOnceDevice struct {
	device.Device
	once sync.Once
}

func (d *closeOnceDevice) Close() { d.once.Do(d.Device.Close) }

// Close stops the netstack and closes the TUN fd. Safe to call more
// than once.
func (p *FDPipe) Close() {
	if !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.logger.Info("mobile: stopping tun2socks on the tun fd")
	close(p.done)
	p.wg.Wait()
	// Stop the netstack's readers before the fd goes: Wait closes the
	// device once they are done, and the Close after it is for a stack
	// that did not. A reader only a close wakes (wgDevice) is stopped
	// first, outside the stack's lock that Wait holds.
	p.stk.Close()
	if d, ok := p.dev.Device.(interface{ stop() }); ok {
		d.stop()
	}
	p.stk.Wait()
	p.dev.Close()
	pipeActive.Store(false)
}

// throughputInterval is how often a pipe logs its rates while traffic
// flows.
var throughputInterval = 10 * time.Second

// tunCounters are a netstack's totals across its NICs. rx is what the
// OS handed the TUN (the apps' uploads), tx what the netstack wrote
// back to it (their downloads).
type tunCounters struct {
	rxPackets, rxBytes, txPackets, txBytes uint64
}

func countersOf(stk *stack.Stack) tunCounters {
	var c tunCounters
	for _, nic := range stk.NICInfo() {
		c.rxPackets += nic.Stats.Rx.Packets.Value()
		c.rxBytes += nic.Stats.Rx.Bytes.Value()
		c.txPackets += nic.Stats.Tx.Packets.Value()
		c.txBytes += nic.Stats.Tx.Bytes.Value()
	}
	return c
}

// logThroughput logs the pipe's packet and byte rates every
// throughputInterval in which traffic flowed, until Close. The line
// names no address.
func (p *FDPipe) logThroughput() {
	defer p.wg.Done()
	ticker := time.NewTicker(throughputInterval)
	defer ticker.Stop()
	last, lastAt := countersOf(p.stk), time.Now()
	for {
		select {
		case <-p.done:
			return
		case now := <-ticker.C:
			cur := countersOf(p.stk)
			if cur.rxBytes != last.rxBytes || cur.txBytes != last.txBytes {
				secs := now.Sub(lastAt).Seconds()
				perSec := func(n, prev uint64) uint64 { return uint64(float64(n-prev) / secs) }
				p.logger.Info("mobile: tun throughput",
					"rx_pkt_s", perSec(cur.rxPackets, last.rxPackets),
					"rx_bytes_s", perSec(cur.rxBytes, last.rxBytes),
					"tx_pkt_s", perSec(cur.txPackets, last.txPackets),
					"tx_bytes_s", perSec(cur.txBytes, last.txBytes))
			}
			last, lastAt = cur, now
		}
	}
}
