// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build windows

package mobile

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/xjasonlyu/tun2socks/v2/core"
	"github.com/xjasonlyu/tun2socks/v2/tunnel"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/redstone-md/veil/core/internal/client"
)

// CallbackPipe drives the tun2socks pipe of a Wintun adapter
// (WintunPipe), whose packets arrive and leave through callbacks
// rather than a fd.
//
// Ingest() injects each IP packet read off the adapter into the
// gVisor netstack; tun2socks's tunnel processor lifts TCP / UDP
// flows off the netstack and dials them through the session. Each
// outbound packet the netstack produces is pulled by an internal
// goroutine and pushed to the emit callback.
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

// attachCallback builds a callback-driven pipe whose flows dial
// through d. Flows go through the client's router: those its direct
// rules match leave through the client's direct dialer. emit may be
// nil, which drops outbound packets.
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
