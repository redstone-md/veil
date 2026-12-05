// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"fmt"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/transport"
)

// attrMap turns slog key/value pairs into key → printed value.
func attrMap(attrs []any) map[string]string {
	m := make(map[string]string, len(attrs)/2)
	for i := 0; i+1 < len(attrs); i += 2 {
		m[attrs[i].(string)] = fmt.Sprint(attrs[i+1])
	}
	return m
}

// TestThroughputAttrsShowWhereTheTimeGoes: rates are per second, CPU
// is a share of one core, GC work is what happened in between, memory
// is in MiB, and the path's figures follow when the transport has them.
func TestThroughputAttrsShowWhereTheTimeGoes(t *testing.T) {
	at := time.Unix(1000, 0)
	prev := pipeSample{
		at:  at,
		tun: tunCounters{rxPackets: 100, rxBytes: 10_000, txPackets: 200, txBytes: 1_000_000},
		cpu: 2 * time.Second, cpuOK: true,
		gcs: 3, gcPause: time.Millisecond,
	}
	cur := pipeSample{
		at:  at.Add(10 * time.Second),
		tun: tunCounters{rxPackets: 1100, rxBytes: 110_000, txPackets: 5200, txBytes: 76_000_000},
		cpu: 7 * time.Second, cpuOK: true,
		gcs: 5, gcPause: 3500 * time.Microsecond,
		heapAlloc: 12 << 20, heapLive: 7 << 20, heapSys: 20 << 20, released: 4 << 20, sys: 31 << 19,
		goroutines: 42, rxQueued: 3 << 20, rxGrown: 5 << 20, streams: 7,
	}
	path := transport.PathStats{
		SRTT: 48 * time.Millisecond, RTTVar: 6 * time.Millisecond,
		Cwnd: 64_000, SendWnd: 131_072, RecvWnd: 262_144, Unsent: 100,
		RetransBytes: 4096, RecvBytes: 9_000_000,
	}

	got := attrMap(throughputAttrs(prev, cur, path, true))
	want := map[string]string{
		"rx_pkt_s": "100", "rx_bytes_s": "10000", "tx_pkt_s": "500", "tx_bytes_s": "7500000",
		"cpu_pct": "50", "gc": "2", "gc_pause_ms": "2.5",
		"heap_mib": "12", "live_mib": "7", "heap_sys_mib": "20", "released_mib": "4", "gcs": "5", "sys_mib": "15.5", "goroutines": "42", "rx_queued_mib": "3", "rx_grown_mib": "5", "streams": "7",
		"srtt_ms": "48", "rttvar_ms": "6", "cwnd": "64000", "snd_wnd": "131072",
		"rcv_wnd": "262144", "unsent": "100", "retrans": "4096", "path_rx": "9000000",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	for _, k := range []string{"cpus", "procs"} {
		if got[k] == "" {
			t.Errorf("line lacks %s", k)
		}
	}

	bare := attrMap(throughputAttrs(pipeSample{at: at}, pipeSample{at: at.Add(time.Second)}, transport.PathStats{}, false))
	for _, k := range []string{"cpu_pct", "srtt_ms"} {
		if _, ok := bare[k]; ok {
			t.Errorf("%s logged without a reading", k)
		}
	}
}

// TestMemoryMovedOnAStep: a memory line is due once the heap or the
// queued receive data has moved a MiB either way, not on jitter.
func TestMemoryMovedOnAStep(t *testing.T) {
	base := pipeSample{heapAlloc: 10 << 20, rxQueued: 2 << 20}
	for _, c := range []struct {
		name string
		cur  pipeSample
		want bool
	}{
		{"jitter", pipeSample{heapAlloc: 10<<20 + 512<<10, rxQueued: 2<<20 - 512<<10}, false},
		{"heap up", pipeSample{heapAlloc: 11 << 20, rxQueued: 2 << 20}, true},
		{"queue down", pipeSample{heapAlloc: 10 << 20, rxQueued: 1 << 20}, true},
	} {
		if got := memoryMoved(base, c.cur); got != c.want {
			t.Errorf("%s: memoryMoved = %v, want %v", c.name, got, c.want)
		}
	}
}
