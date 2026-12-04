// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package mobile bridges an OS-supplied packet tunnel to the Veil
// session's SOCKS5 listener. Two shapes are exposed because the two
// mobile platforms expose tunnels very differently:
//
//   - FDPipe — Android. The OS hands us a TUN file descriptor. We
//     build a tun2socks gVisor netstack pinned to that fd, which
//     dials each TCP/UDP flow it lifts off the TUN on the live
//     session, or direct through a socket VpnService.protect keeps
//     out of the TUN when the client's rules match it. tun2socks's
//     engine package is not used: it exits the process on a start
//     error and replaces the log tun2socks writes to.
//
//   - CallbackPipe — iOS. NEPacketTunnelProvider exposes
//     packetFlow.readPackets / writePackets callbacks rather than a
//     fd. We set up a parallel netstack with a custom
//     channel.Endpoint as the LinkEndpoint: Ingest() injects packets
//     read off packetFlow into the netstack, and an outbound
//     goroutine pulls packets the netstack has produced and forwards
//     them to the registered emit callback (which the Swift side
//     plugs into packetFlow.writePackets).
//
// Engine constraints: tun2socks's tunnel and log packages keep state
// in process-wide singletons (`tunnel.T()` and its logger are global).
// Both pipes build their own stack but share the global `tunnel.T()`
// dialer hookup. We mirror that with a package-level flag so two
// pipes cannot coexist. The mobile clients only
// ever run one tunnel per process, so the constraint is not a
// usability limitation.

package mobile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/core/device"
	"github.com/xjasonlyu/tun2socks/v2/core/device/fdbased"
	"github.com/xjasonlyu/tun2socks/v2/tunnel"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/redstone-md/veil/core/internal/client"
)

// pipeActive guards the per-process tun2socks state. Only one pipe
// (FDPipe or CallbackPipe) may run at a time.
var pipeActive atomic.Bool

// FDPipe owns a TUN file descriptor and runs a tun2socks netstack
// between it and the Veil session.
type FDPipe struct {
	dev    device.Device
	stk    *stack.Stack
	logger *slog.Logger

	closed atomic.Bool
}

// AttachFD starts a tun2socks netstack on fd. On success the pipe owns
// fd and closes it on Close; on error fd stays the caller's.
//
// The pipe opens a session stream for every new TCP / UDP flow
// tun2socks lifts off the TUN, except those the client's router sends
// direct (outbound.Router.DialTUN): its direct rules and the rules its
// server requires. The client's direct dialer must keep its sockets
// out of this TUN (ProtectedDial) or refuse them (Unprotected).
// Returns an error if another pipe (FD or callback) is already running
// in this process.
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
	dev, err := fdbased.Open(strconv.Itoa(fd), 1500, 0)
	if err != nil {
		pipeActive.Store(false)
		return nil, fmt.Errorf("mobile: open tun fd: %w", err)
	}
	return attachDevice(dev, cli, logger)
}

// attachDevice runs the netstack on dev for AttachFD, which holds the
// pipe slot. On error dev is left open: its fd stays the caller's.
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
	return &FDPipe{dev: once, stk: stk, logger: logger}, nil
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
	// Stop the netstack's readers before the fd goes: Wait closes the
	// device once they are done, and the Close after it is for a stack
	// that did not.
	p.stk.Close()
	p.stk.Wait()
	p.dev.Close()
	pipeActive.Store(false)
}

// CallbackPipe drives an iOS-side tun2socks pipe whose underlying
// transport is a pair of Swift callbacks (packetFlow.readPackets ↔
// packetFlow.writePackets) rather than a fd.
//
// Ingest() injects each IP packet read from packetFlow into the
// gVisor netstack; tun2socks's tunnel processor lifts TCP / UDP
// flows off the netstack and dials them through the SOCKS5 listener.
// Each outbound packet the netstack produces is pulled by an
// internal goroutine and pushed to the emit callback the Swift side
// registered via veil_ne_start.
type CallbackPipe struct {
	emit   func([]byte, int)
	cli    *client.Client
	logger *slog.Logger

	endpoint *channel.Endpoint
	stk      *stack.Stack

	ctx    context.Context
	cancel context.CancelFunc

	closed atomic.Bool
	wg     sync.WaitGroup
}

// AttachCallback prepares a callback-driven pipe. The supplied emit
// function may be nil; if so the pipe drops outbound packets but
// still terminates inbound flows through SOCKS5 (handy for tests
// that drive only the ingress side).
//
// Flows go through the client's router: those its direct rules match
// leave through the client's direct dialer. On iOS that is a plain
// socket, which never re-enters the tunnel: the system keeps traffic
// of the packet tunnel provider's own process out of its tunnel.
func AttachCallback(emit func([]byte, int), cli *client.Client, logger *slog.Logger) (*CallbackPipe, error) {
	if cli == nil {
		return nil, errors.New("mobile: nil client")
	}
	return attachCallback(emit, newSessionDialer(cli), logger)
}

// attachCallback builds a callback-driven pipe whose flows dial
// through d.
func attachCallback(emit func([]byte, int), d *sessionDialer, logger *slog.Logger) (*CallbackPipe, error) {
	cli := d.cli
	if logger == nil {
		logger = slog.Default()
	}
	if !pipeActive.CompareAndSwap(false, true) {
		return nil, errors.New("mobile: another tun2socks pipe is already running in this process")
	}

	logger.Info("mobile: starting callback-driven tun2socks pipe (in-process dialer)")

	useEngineLogger(logger)
	tunnel.T().SetDialer(d)
	tunnel.T().ProcessAsync()

	const queueLen = 512
	const mtu = 1500
	endpoint := channel.New(queueLen, mtu, "")

	stk, err := core.CreateStack(&core.Config{
		LinkEndpoint:     endpoint,
		TransportHandler: tunnel.T(),
	})
	if err != nil {
		endpoint.Close()
		pipeActive.Store(false)
		return nil, fmt.Errorf("mobile: create stack: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	p := &CallbackPipe{
		emit:     emit,
		cli:      cli,
		logger:   logger,
		endpoint: endpoint,
		stk:      stk,
		ctx:      ctx,
		cancel:   cancel,
	}
	p.wg.Add(1)
	go p.outboundLoop()
	return p, nil
}

// Ingest pushes one IP packet into the netstack. family is 4 for
// AF_INET, 6 for AF_INET6. Packets that don't decode as a known IP
// version are silently dropped.
func (p *CallbackPipe) Ingest(packet []byte, family int) {
	if p.closed.Load() || len(packet) == 0 {
		return
	}
	pkt := stack.NewPacketBuffer(stack.PacketBufferOptions{
		Payload: buffer.MakeWithData(packet),
	})
	defer pkt.DecRef()

	// Trust the Swift side's family hint when the packet's first
	// nibble is ambiguous (zero), otherwise pick from the IP header
	// which is authoritative.
	switch header.IPVersion(packet) {
	case header.IPv4Version:
		p.endpoint.InjectInbound(header.IPv4ProtocolNumber, pkt)
	case header.IPv6Version:
		p.endpoint.InjectInbound(header.IPv6ProtocolNumber, pkt)
	default:
		if family == 6 {
			p.endpoint.InjectInbound(header.IPv6ProtocolNumber, pkt)
		} else {
			p.endpoint.InjectInbound(header.IPv4ProtocolNumber, pkt)
		}
	}
}

// outboundLoop drains packets the netstack has produced (responses
// to ingressed flows, RSTs etc.) and pushes them to the emit
// callback. The loop exits when the pipe is closed.
func (p *CallbackPipe) outboundLoop() {
	defer p.wg.Done()
	for {
		pkt := p.endpoint.ReadContext(p.ctx)
		if pkt == nil {
			return // ctx cancelled
		}
		if p.emit != nil {
			buf := pkt.ToBuffer()
			data := buf.Flatten()
			buf.Release()
			family := 4
			if len(data) > 0 && header.IPVersion(data) == header.IPv6Version {
				family = 6
			}
			p.emit(data, family)
		}
		pkt.DecRef()
	}
}

// Close tears the pipe down: cancel the outbound loop, close the
// stack, release the global pipe slot.
func (p *CallbackPipe) Close() {
	if !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.logger.Info("mobile: stopping callback-driven tun2socks pipe")
	p.cancel()
	p.endpoint.Close()
	p.stk.Close()
	p.stk.Wait()
	p.wg.Wait()
	pipeActive.Store(false)
}
