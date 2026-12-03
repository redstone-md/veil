// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package proxy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/outbound"
	"github.com/redstone-md/veil/core/internal/session"
)

// udpDirectDialTimeout bounds opening a direct UDP socket, which may
// resolve a domain first. The association's single reader waits on
// it, so a slow resolver must not stall the association's other flows
// for long.
const udpDirectDialTimeout = 5 * time.Second

// udpFlowMux multiplexes the datagrams of one SOCKS5 UDP association
// onto one flow per (src_addr, dst_addr) pair.
//
// The router decides each destination on its own: a flow either rides
// a Datagram stream of the current session or uses a UDP socket dialed
// directly, so one association can mix both. The src_addr lets replies
// reach the right client when several apps share the SOCKS5 listener.
// A flow lasts until the association ends or udpFlowIdleTimeout passes
// without traffic in either direction.
type udpFlowMux struct {
	ctx     context.Context
	session func() *session.Session
	router  *outbound.Router
	relay   *net.UDPConn
	counter ByteCounter
	logger  *slog.Logger
	done    chan struct{}

	mu    sync.Mutex
	flows map[string]*udpFlow
}

// tunnelDatagrams frames datagrams on a Veil Datagram stream.
type tunnelDatagrams struct {
	*session.Stream
}

func (t tunnelDatagrams) Read(p []byte) (int, error) {
	return session.ReadDatagram(t.Stream, p)
}

func (t tunnelDatagrams) Write(p []byte) (int, error) {
	if err := session.WriteDatagram(t.Stream, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

type udpFlow struct {
	src *net.UDPAddr
	dst frame.Address
	// conn carries whole datagrams: each Write sends one, each Read
	// returns one.
	conn io.ReadWriteCloser
	// count accounts tunnelled bytes; nil for a direct flow, which
	// never touches the tunnel.
	count ByteCounter
	// last is the time of the latest datagram either way, in Unix
	// nanoseconds.
	last atomic.Int64
}

func (f *udpFlow) touch() { f.last.Store(time.Now().UnixNano()) }

func newUDPFlowMux(ctx context.Context, sess func() *session.Session, router *outbound.Router, relay *net.UDPConn, counter ByteCounter, logger *slog.Logger) *udpFlowMux {
	m := &udpFlowMux{
		ctx: ctx, session: sess, router: router, relay: relay,
		counter: counter, logger: logger,
		done:  make(chan struct{}),
		flows: make(map[string]*udpFlow),
	}
	go m.sweepIdle()
	return m
}

// send forwards one client→destination datagram, opening the flow the
// first time it sees a new (src,dst) pair.
func (m *udpFlowMux) send(src *net.UDPAddr, dst frame.Address, payload []byte) {
	key := src.String() + "|" + dst.String()
	m.mu.Lock()
	f, ok := m.flows[key]
	m.mu.Unlock()

	if !ok {
		var err error
		if f, err = m.open(src, dst); err != nil {
			m.logger.Debug("udp open flow", "err", err, "dst", dst.String())
			return
		}
		m.mu.Lock()
		// Re-check under lock in case a parallel send raced us.
		if existing, dup := m.flows[key]; dup {
			m.mu.Unlock()
			_ = f.conn.Close()
			f = existing
		} else {
			m.flows[key] = f
			m.mu.Unlock()
			go m.readLoop(key, f)
		}
	}

	if _, err := f.conn.Write(payload); err != nil {
		m.logger.Debug("udp write datagram", "err", err)
		m.drop(key, f)
		return
	}
	f.touch()
	if f.count != nil {
		f.count(int64(len(payload)), 0)
	}
}

// open starts a flow to dst the way the router decides. A failed
// direct dial drops the datagram and never falls back to the tunnel:
// that would hand the exit a destination the user keeps off it.
func (m *udpFlowMux) open(src *net.UDPAddr, dst frame.Address) (*udpFlow, error) {
	f := &udpFlow{src: src, dst: dst}
	f.touch()
	if d := m.router.Route(dst); d.Direct {
		ctx, cancel := context.WithTimeout(m.ctx, udpDirectDialTimeout)
		defer cancel()
		conn, err := m.router.Dial(ctx, "udp", dst)
		if err != nil {
			return nil, err
		}
		m.logger.Debug("socks5 udp direct", "dst", dst.String(), "rule", d.Rule)
		f.conn = conn
		return f, nil
	}
	sess := m.session()
	if sess == nil {
		return nil, errors.New("no session")
	}
	st, err := sess.OpenStreamWithType(m.ctx, dst, frame.StreamTypeDatagram)
	if err != nil {
		return nil, err
	}
	f.conn, f.count = tunnelDatagrams{st}, m.counter
	return f, nil
}

// readLoop pumps destination → client for one flow. Wraps each
// datagram in the SOCKS5 UDP framing with src=dst so the client app
// sees the reply as if it came directly from the destination it sent
// to.
func (m *udpFlowMux) readLoop(key string, f *udpFlow) {
	defer m.drop(key, f)
	buf := bufpool.Get(session.MaxDatagramSize)
	defer bufpool.Put(buf)
	for {
		n, err := f.conn.Read(buf)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, session.ErrStreamClosed) && !errors.Is(err, net.ErrClosed) {
				m.logger.Debug("udp read datagram", "err", err)
			}
			return
		}
		pkt, err := encodeSocksUDPPacket(f.dst, buf[:n])
		if err != nil {
			continue
		}
		if _, err := m.relay.WriteToUDP(pkt, f.src); err != nil {
			m.logger.Debug("udp relay write", "err", err)
			return
		}
		f.touch()
		if f.count != nil {
			f.count(0, int64(n))
		}
	}
}

// sweepIdle drops flows idle for udpFlowIdleTimeout until the mux
// closes.
func (m *udpFlowMux) sweepIdle() {
	t := time.NewTicker(udpFlowIdleTimeout / 3)
	defer t.Stop()
	for {
		select {
		case <-m.done:
			return
		case now := <-t.C:
			cutoff := now.Add(-udpFlowIdleTimeout).UnixNano()
			m.mu.Lock()
			for key, f := range m.flows {
				if f.last.Load() < cutoff {
					delete(m.flows, key)
					_ = f.conn.Close()
				}
			}
			m.mu.Unlock()
		}
	}
}

// drop closes f and forgets it, unless key already names a newer flow.
func (m *udpFlowMux) drop(key string, f *udpFlow) {
	m.mu.Lock()
	if m.flows[key] == f {
		delete(m.flows, key)
	}
	m.mu.Unlock()
	_ = f.conn.Close()
}

// close tears down every active flow. Called when the association
// ends.
func (m *udpFlowMux) close() {
	close(m.done)
	m.mu.Lock()
	flows := m.flows
	m.flows = make(map[string]*udpFlow)
	m.mu.Unlock()
	for _, f := range flows {
		_ = f.conn.Close()
	}
}
