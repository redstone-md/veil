// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"math"
	"runtime"
	"runtime/metrics"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/redstone-md/veil/core/internal/transport"
)

// throughputInterval is how often a pipe logs its rates while traffic
// flows. Between those lines it samples every sampleInterval and logs
// its memory whenever that has moved memoryStep since the last line,
// so a climb to the extension's memory limit shows before the kill.
var (
	throughputInterval = 10 * time.Second
	sampleInterval     = time.Second
)

// memoryStep is the change in Go heap or queued receive data that
// earns a memory line between throughput lines.
const memoryStep = 1 << 20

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

// pipeSample is one reading of what a throughput line compares: the
// netstack's counters, the process's CPU time and the Go runtime's
// memory and GC totals.
type pipeSample struct {
	at  time.Time
	tun tunCounters

	cpu   time.Duration // user + system
	cpuOK bool

	gcs        uint32
	gcPause    time.Duration
	heapAlloc  uint64
	heapLive   uint64 // heap the last collection found in use
	heapSys    uint64
	released   uint64 // heap returned to the OS
	sys        uint64
	goroutines int
	rxQueued   int64 // session bytes received, not yet taken by the netstack
	rxGrown    int64 // session window growth past the initial windows
	streams    int   // session streams open
}

func (p *FDPipe) sample() pipeSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cpu, cpuOK := processCPU()
	live := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(live)
	var rxQueued, rxGrown int64
	var streams int
	if sess := p.cli.Session(); sess != nil {
		rxQueued, rxGrown, streams = sess.RecvQueued(), sess.RecvGrown(), sess.StreamCount()
	}
	return pipeSample{
		at:         time.Now(),
		tun:        countersOf(p.stk),
		cpu:        cpu,
		cpuOK:      cpuOK,
		gcs:        ms.NumGC,
		gcPause:    time.Duration(ms.PauseTotalNs),
		heapAlloc:  ms.HeapAlloc,
		heapLive:   live[0].Value.Uint64(),
		heapSys:    ms.HeapSys,
		released:   ms.HeapReleased,
		sys:        ms.Sys,
		goroutines: runtime.NumGoroutine(),
		rxQueued:   rxQueued,
		rxGrown:    rxGrown,
		streams:    streams,
	}
}

// logThroughput logs where the pipe's time goes every
// throughputInterval in which traffic flowed, and its memory in between
// when it jumps, until Close, measuring from first. No line names an
// address.
func (p *FDPipe) logThroughput(first pipeSample) {
	defer p.wg.Done()
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	last, logged := first, first
	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
			cur := p.sample()
			switch {
			case cur.at.Sub(last.at) >= throughputInterval:
				if cur.tun.rxBytes != last.tun.rxBytes || cur.tun.txBytes != last.tun.txBytes {
					path, pathOK := p.cli.PathStats()
					p.logger.Info("mobile: tun throughput", throughputAttrs(last, cur, path, pathOK)...)
				}
				last, logged = cur, cur
			case memoryMoved(logged, cur):
				p.logger.Info("mobile: memory", memoryAttrs(cur)...)
				logged = cur
			}
		}
	}
}

// memoryMoved reports whether the Go heap or the queued receive data
// differs by memoryStep or more between two samples.
func memoryMoved(a, b pipeSample) bool {
	apart := func(x, y int64) bool { return max(x-y, y-x) >= memoryStep }
	return apart(int64(a.heapAlloc), int64(b.heapAlloc)) || apart(a.rxQueued, b.rxQueued)
}

// memoryAttrs are the memory figures of one sample: the heap now,
// what of it the last collection found live, what Go holds from the OS
// and has handed back, and the collections so far.
func memoryAttrs(s pipeSample) []any {
	return []any{
		"heap_mib", mib(s.heapAlloc),
		"live_mib", mib(s.heapLive),
		"heap_sys_mib", mib(s.heapSys),
		"released_mib", mib(s.released),
		"gcs", s.gcs,
		"sys_mib", mib(s.sys),
		"goroutines", s.goroutines,
		"rx_queued_mib", mib(uint64(max(s.rxQueued, 0))),
		"rx_grown_mib", mib(uint64(max(s.rxGrown, 0))),
		"streams", s.streams,
	}
}

// throughputAttrs are the attributes of the line comparing cur with
// prev: per-second TUN rates, CPU as a percentage of one core, GC work
// in between, memory now and, when known, the transport's path.
func throughputAttrs(prev, cur pipeSample, path transport.PathStats, pathOK bool) []any {
	secs := cur.at.Sub(prev.at).Seconds()
	perSec := func(n, was uint64) uint64 { return uint64(float64(n-was) / secs) }
	attrs := []any{
		"rx_pkt_s", perSec(cur.tun.rxPackets, prev.tun.rxPackets),
		"rx_bytes_s", perSec(cur.tun.rxBytes, prev.tun.rxBytes),
		"tx_pkt_s", perSec(cur.tun.txPackets, prev.tun.txPackets),
		"tx_bytes_s", perSec(cur.tun.txBytes, prev.tun.txBytes),
	}
	if prev.cpuOK && cur.cpuOK {
		attrs = append(attrs, "cpu_pct", math.Round((cur.cpu-prev.cpu).Seconds()/secs*100))
	}
	attrs = append(attrs,
		"cpus", runtime.NumCPU(),
		"procs", runtime.GOMAXPROCS(0),
		"gc", cur.gcs-prev.gcs,
		"gc_pause_ms", tenths(float64(cur.gcPause-prev.gcPause)/float64(time.Millisecond)),
	)
	attrs = append(attrs, memoryAttrs(cur)...)
	if pathOK {
		attrs = append(attrs,
			"srtt_ms", path.SRTT.Milliseconds(),
			"rttvar_ms", path.RTTVar.Milliseconds(),
			"cwnd", path.Cwnd,
			"snd_wnd", path.SendWnd,
			"rcv_wnd", path.RecvWnd,
			"unsent", path.Unsent,
			"retrans", path.RetransBytes,
			"path_rx", path.RecvBytes,
		)
	}
	return attrs
}

func mib(b uint64) float64 { return tenths(float64(b) / (1 << 20)) }

func tenths(x float64) float64 { return math.Round(x*10) / 10 }
