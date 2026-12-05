// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"math"
	"runtime"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip/stack"

	"github.com/redstone-md/veil/core/internal/transport"
)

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
	heapSys    uint64
	sys        uint64
	goroutines int
	rxQueued   int64 // session bytes received, not yet taken by the netstack
}

func (p *FDPipe) sample() pipeSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cpu, cpuOK := processCPU()
	var rxQueued int64
	if sess := p.cli.Session(); sess != nil {
		rxQueued = sess.RecvQueued()
	}
	return pipeSample{
		at:         time.Now(),
		tun:        countersOf(p.stk),
		cpu:        cpu,
		cpuOK:      cpuOK,
		gcs:        ms.NumGC,
		gcPause:    time.Duration(ms.PauseTotalNs),
		heapAlloc:  ms.HeapAlloc,
		heapSys:    ms.HeapSys,
		sys:        ms.Sys,
		goroutines: runtime.NumGoroutine(),
		rxQueued:   rxQueued,
	}
}

// logThroughput logs where the pipe's time goes every
// throughputInterval in which traffic flowed, until Close. The line
// names no address.
func (p *FDPipe) logThroughput() {
	defer p.wg.Done()
	ticker := time.NewTicker(throughputInterval)
	defer ticker.Stop()
	last := p.sample()
	for {
		select {
		case <-p.done:
			return
		case <-ticker.C:
			cur := p.sample()
			if cur.tun.rxBytes != last.tun.rxBytes || cur.tun.txBytes != last.tun.txBytes {
				path, pathOK := p.cli.PathStats()
				p.logger.Info("mobile: tun throughput", throughputAttrs(last, cur, path, pathOK)...)
			}
			last = cur
		}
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
		"heap_mib", mib(cur.heapAlloc),
		"heap_sys_mib", mib(cur.heapSys),
		"sys_mib", mib(cur.sys),
		"goroutines", cur.goroutines,
		"rx_queued_mib", mib(uint64(max(cur.rxQueued, 0))),
	)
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
