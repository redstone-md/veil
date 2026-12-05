// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Package relay splices a Veil stream to a plain net.Conn in both
// directions with as little memory and copying as possible. It is
// the shared data-path core of the server's forwarder and the
// client's SOCKS5 front-end.
//
// Memory: io.Copy would allocate a 32 KiB buffer per direction per
// connection and pin it for the connection's whole life — 32 MiB of
// mostly idle buffers for 500 keep-alive connections. Here
//
//   - stream → conn uses Stream.CopyTo, which hands received record
//     buffers straight to the socket (vectored), holding nothing
//     while idle;
//   - conn → stream, on Unix sockets, attempts a non-blocking read
//     into a pooled buffer and returns the buffer to the pool before
//     parking on the netpoller (see readPooled), so an idle
//     connection owns no read buffer at all. Other platforms fall
//     back to a pooled buffer held across the blocking read.
package relay

import (
	"errors"
	"io"
	"sync"
	"time"

	"github.com/redstone-md/veil/core/internal/bufpool"
	"github.com/redstone-md/veil/core/internal/session"
)

// readBufSize is the pooled read size for conn → stream. 32 KiB
// fills a little over two 14 KiB frames per read, which the stream
// write path seals under one lock and one transport write.
const readBufSize = 32 * 1024

// Counter observes bytes moved in one direction. Returning false
// stops that direction (used for quota enforcement). nil = no-op.
type Counter func(n int) bool

// Pipe runs both directions until each has finished, then returns.
//
// fromConn counts bytes read from c and sent into st; toConn counts
// bytes received on st and written to c. A clean EOF on c half-closes
// the stream (STREAM_CLOSE) and vice versa (TCP FIN via CloseWrite);
// any error tears both sides down so neither goroutine can linger on
// a dead peer.
func Pipe(st *session.Stream, c io.ReadWriteCloser, fromConn, toConn Counter) (sent, received int64) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var err error
		received, err = st.CopyTo(c, toConn)
		if err != nil {
			_ = c.Close()
			_ = st.CloseRead()
			_ = st.Close()
			return
		}
		closeWrite(c)
	}()
	var err error
	sent, err = ConnToStream(st, c, fromConn)
	_ = st.Close()
	if err != nil {
		// Hard failure (or quota): unblock the other direction too —
		// closing c stops writes into it, and an expired read
		// deadline wakes CopyTo if the peer is silent.
		_ = c.Close()
		_ = st.SetReadDeadline(time.Now())
	}
	wg.Wait()
	return sent, received
}

// ConnToStream copies c into st until EOF. A nil error means c
// reached a clean EOF.
func ConnToStream(st *session.Stream, c io.Reader, count Counter) (int64, error) {
	var total int64
	for {
		buf, n, err := readPooled(c)
		if n > 0 {
			if count != nil && !count(n) {
				bufpool.Put(buf)
				return total, session.ErrCopyAborted
			}
			_, werr := st.Write(buf[:n])
			bufpool.Put(buf)
			total += int64(n)
			if werr != nil {
				return total, werr
			}
		} else {
			bufpool.Put(buf)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			return total, err
		}
	}
}

func closeWrite(c io.Closer) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = c.Close()
}

// readBlocking is the portable fallback: a pooled buffer held across
// a normal blocking Read.
func readBlocking(c io.Reader) ([]byte, int, error) {
	buf := bufpool.Get(readBufSize)
	n, err := c.Read(buf)
	return buf, n, err
}

// PipeStreams splices two Veil streams (a bridge in relay mode:
// client stream ↔ upstream stream). Each direction hands received
// record buffers straight to the other stream's write path; END_STREAM
// is propagated as a half-close, an error tears both down. aToB counts
// bytes moved from a to b.
func PipeStreams(a, b *session.Stream, aToB, bToA Counter) (ab, ba int64) {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var err error
		ba, err = b.CopyTo(a, bToA)
		if err != nil {
			abortStreams(a, b)
			return
		}
		_ = a.Close()
	}()
	var err error
	ab, err = a.CopyTo(b, aToB)
	if err != nil {
		abortStreams(a, b)
	} else {
		_ = b.Close()
	}
	wg.Wait()
	return ab, ba
}

func abortStreams(ss ...*session.Stream) {
	now := time.Now()
	for _, s := range ss {
		_ = s.CloseRead()
		_ = s.Close()
		_ = s.SetDeadline(now)
	}
}
