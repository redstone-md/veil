// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package relay

import (
	"io"
	"net"
	"syscall"

	"github.com/redstone-md/veil/core/internal/bufpool"
)

// readPooled reads from c without holding a buffer while parked.
//
// For sockets exposing syscall.RawConn, the read callback grabs a
// pooled buffer, tries a non-blocking read(2) and — on EAGAIN — puts
// the buffer back before returning false, which tells the runtime to
// park the goroutine on the netpoller until the fd is readable and
// then invoke the callback again. Read deadlines on c still apply.
func readPooled(c io.Reader) ([]byte, int, error) {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return readBlocking(c)
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return readBlocking(c)
	}
	var (
		buf  []byte
		n    int
		rerr error
	)
	err = rc.Read(func(fd uintptr) bool {
		buf = bufpool.Get(readBufSize)
		for {
			n, rerr = syscall.Read(int(fd), buf)
			if rerr == syscall.EINTR {
				continue
			}
			break
		}
		if rerr == syscall.EAGAIN || rerr == syscall.EWOULDBLOCK {
			bufpool.Put(buf)
			buf = nil
			return false
		}
		return true
	})
	if err != nil {
		bufpool.Put(buf)
		return nil, 0, err
	}
	if rerr != nil {
		bufpool.Put(buf)
		return nil, 0, &net.OpError{Op: "read", Net: "tcp", Err: rerr}
	}
	if n <= 0 {
		bufpool.Put(buf)
		return nil, 0, io.EOF
	}
	return buf, n, nil
}
