// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package realitytr

import (
	"net"
	"sync"

	"github.com/redstone-md/veil/core/internal/bufpool"
)

// corkConn sits between a TLS connection and its TCP socket. crypto/tls
// (and uTLS) issue one socket write per TLS record, so a 64 KiB batch
// from the session's write coalescer would cost five syscalls. While
// corked, record writes are gathered in a pooled buffer and released
// as a single write by uncork — the userspace equivalent of TCP_CORK,
// scoped to exactly one application Write.
//
// Writes that happen while not corked (handshake, alerts, KeyUpdate
// responses triggered from the read side) pass straight through. The
// mutex keeps byte order intact when such a write races a corked
// batch: a write that arrives while corked is queued behind the batch.
type corkConn struct {
	net.Conn

	mu     sync.Mutex
	corked bool
	buf    []byte
	err    error
}

func (c *corkConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, c.err
	}
	if !c.corked {
		return c.Conn.Write(p)
	}
	if cap(c.buf)-len(c.buf) < len(p) {
		nb := bufpool.Get(max(len(c.buf)+len(p), 2*cap(c.buf), 32*1024))[:len(c.buf)]
		copy(nb, c.buf)
		bufpool.Put(c.buf)
		c.buf = nb
	}
	c.buf = append(c.buf, p...)
	return len(p), nil
}

func (c *corkConn) cork() {
	c.mu.Lock()
	c.corked = true
	c.mu.Unlock()
}

// uncork flushes the gathered records with one socket write.
func (c *corkConn) uncork() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.corked = false
	if len(c.buf) > 0 && c.err == nil {
		if _, err := c.Conn.Write(c.buf); err != nil {
			c.err = err
		}
	}
	bufpool.Put(c.buf)
	c.buf = nil
	return c.err
}

// corkedWrite runs one TLS Write with the socket corked.
func corkedWrite(cc *corkConn, write func([]byte) (int, error), p []byte) (int, error) {
	if len(p) <= 16*1024 {
		// One record at most: corking would only add a copy.
		return write(p)
	}
	cc.cork()
	n, err := write(p)
	if ferr := cc.uncork(); err == nil && ferr != nil {
		return n, ferr
	}
	return n, err
}
