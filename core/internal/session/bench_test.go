// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package session_test

import (
	"context"
	"crypto/rand"
	"io"
	"sync"
	"testing"

	"github.com/redstone-md/veil/core/internal/frame"
	"github.com/redstone-md/veil/core/internal/session"
)

// BenchmarkSessionParallelStreams measures aggregate throughput when
// 16 streams push concurrently over one session — the typical
// browser / speedtest fan-out.
//
//	go test -run=^$ -bench=BenchmarkSessionParallelStreams -benchmem ./internal/session/
func BenchmarkSessionParallelStreams(b *testing.B) {
	cli, srv, cleanup := mustPair(b)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()

	const streams = 16
	const chunkSize = 32 * 1024
	chunk := make([]byte, chunkSize)
	_, _ = rand.Read(chunk)

	go func() {
		for {
			st, err := srv.AcceptStream(context.Background())
			if err != nil {
				return
			}
			go func(st *session.Stream) { _, _ = io.Copy(io.Discard, st) }(st)
		}
	}()

	sts := make([]*session.Stream, streams)
	for i := range sts {
		st, err := cli.OpenStream(context.Background(), frame.Address{Host: "bench", Port: uint16(i + 1)})
		if err != nil {
			b.Fatalf("open: %v", err)
		}
		sts[i] = st
	}

	b.ReportAllocs()
	b.SetBytes(int64(chunkSize))
	b.ResetTimer()
	var wg sync.WaitGroup
	per := b.N / streams
	rem := b.N % streams
	for i, st := range sts {
		n := per
		if i < rem {
			n++
		}
		wg.Add(1)
		go func(st *session.Stream, n int) {
			defer wg.Done()
			for j := 0; j < n; j++ {
				if _, err := st.Write(chunk); err != nil {
					b.Errorf("write: %v", err)
					return
				}
			}
		}(st, n)
	}
	wg.Wait()
	b.StopTimer()
	for _, st := range sts {
		_ = st.Close()
	}
}

// BenchmarkSessionSmallWrites measures the per-frame overhead of
// interactive traffic (SSH keystrokes, game ticks, RPC): 256-byte
// writes on 8 concurrent streams.
func BenchmarkSessionSmallWrites(b *testing.B) {
	cli, srv, cleanup := mustPair(b)
	defer cleanup()
	go func() { _ = srv.Run() }()
	go func() { _ = cli.Run() }()

	const streams = 8
	msg := make([]byte, 256)
	go func() {
		for {
			st, err := srv.AcceptStream(context.Background())
			if err != nil {
				return
			}
			go func(st *session.Stream) { _, _ = io.Copy(io.Discard, st) }(st)
		}
	}()
	sts := make([]*session.Stream, streams)
	for i := range sts {
		st, err := cli.OpenStream(context.Background(), frame.Address{Host: "bench", Port: uint16(i + 1)})
		if err != nil {
			b.Fatalf("open: %v", err)
		}
		sts[i] = st
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(msg)))
	b.ResetTimer()
	var wg sync.WaitGroup
	per := b.N/streams + 1
	for _, st := range sts {
		wg.Add(1)
		go func(st *session.Stream) {
			defer wg.Done()
			for j := 0; j < per; j++ {
				if _, err := st.Write(msg); err != nil {
					b.Errorf("write: %v", err)
					return
				}
			}
		}(st)
	}
	wg.Wait()
	b.StopTimer()
	for _, st := range sts {
		_ = st.Close()
	}
}
