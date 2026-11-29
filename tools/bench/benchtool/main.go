// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

// Command benchtool is the load generator behind tools/bench/run.sh.
// It is deliberately dependency-free (standard library only) so it
// measures the proxies, not itself.
//
//	benchtool keygen <path>                 write a Veil X25519 keypair, print the public key
//	benchtool dest <addr>                   TLS 1.3 + h2 origin (the Reality "target")
//	benchtool target <addr>                 traffic source/sink (protocol below)
//	benchtool delay <listen> <to> <ms>      TCP relay adding <ms> one-way delay per direction
//	benchtool run <socks5> <target>         full suite: throughput, latency, setup, 500 idle conns
//	benchtool single <socks5> <target> <n>  one download + one upload of n bytes
//
// Target protocol: the client sends mode (1 byte) + n (uint64 BE).
// 'D' = server streams n bytes, 'U' = server reads n bytes then acks
// with one byte, 'E' = echo until EOF.
package main

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"
)

func main() {
	switch os.Args[1] {
	case "keygen": // keygen <path>  -> writes "priv\npub\n", prints pub
		k, _ := ecdh.X25519().GenerateKey(rand.Reader)
		priv := base64.StdEncoding.EncodeToString(k.Bytes())
		pub := base64.StdEncoding.EncodeToString(k.PublicKey().Bytes())
		_ = os.WriteFile(os.Args[2], []byte(priv+"\n"+pub+"\n"), 0o600)
		fmt.Println(pub)
	case "dest":
		dest(os.Args[2])
	case "target":
		target(os.Args[2])
	case "run":
		run(os.Args[2], os.Args[3])
	case "delay": // delay <listen> <target> <one-way ms>
		ms, _ := strconv.Atoi(os.Args[4])
		delayProxy(os.Args[2], os.Args[3], time.Duration(ms)*time.Millisecond)
	case "single": // single <proxy> <target> <bytes>
		n, _ := strconv.ParseInt(os.Args[4], 10, 64)
		d, err := download(os.Args[2], os.Args[3], n)
		check(err)
		fmt.Printf("download_1x_mbps %.0f\n", mbps(n, d))
		d, err = upload(os.Args[2], os.Args[3], n)
		check(err)
		fmt.Printf("upload_1x_mbps %.0f\n", mbps(n, d))
	}
}

func dest(addr string) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "bench.local"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), DNSNames: []string{"bench.local"}}
	der, _ := x509.CreateCertificate(rand.Reader, tpl, tpl, &priv.PublicKey, priv)
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	srv := &http.Server{Addr: addr, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, NextProtos: []string{"h2", "http/1.1"}},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("hello")) })}
	panic(srv.ListenAndServeTLS("", ""))
}

// target protocol: 1 byte mode + 8 byte n.
func target(addr string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		panic(err)
	}
	src := make([]byte, 256*1024)
	_, _ = rand.Read(src)
	for {
		c, err := ln.Accept()
		if err != nil {
			continue
		}
		go func(c net.Conn) {
			defer c.Close()
			var h [9]byte
			if _, err := io.ReadFull(c, h[:]); err != nil {
				return
			}
			n := int64(binary.BigEndian.Uint64(h[1:]))
			switch h[0] {
			case 'D':
				for n > 0 {
					m := min(n, int64(len(src)))
					if _, err := c.Write(src[:m]); err != nil {
						return
					}
					n -= m
				}
			case 'U':
				_, _ = io.CopyN(io.Discard, c, n)
				_, _ = c.Write([]byte{1})
			case 'E':
				_, _ = io.Copy(c, c)
			}
		}(c)
	}
}

func socksDial(proxy, target string) (net.Conn, error) {
	c, err := net.Dial("tcp", proxy)
	if err != nil {
		return nil, err
	}
	host, ps, _ := net.SplitHostPort(target)
	port, _ := strconv.Atoi(ps)
	ip := net.ParseIP(host).To4()
	req := []byte{5, 1, 0, 5, 1, 0, 1}
	req = append(req, ip...)
	req = append(req, byte(port>>8), byte(port))
	if _, err := c.Write(req); err != nil {
		return nil, err
	}
	var resp [2 + 10]byte
	if _, err := io.ReadFull(c, resp[:]); err != nil {
		c.Close()
		return nil, err
	}
	if resp[3] != 0 {
		c.Close()
		return nil, fmt.Errorf("socks rep %d", resp[3])
	}
	return c, nil
}

func req(mode byte, n int64) []byte {
	b := make([]byte, 9)
	b[0] = mode
	binary.BigEndian.PutUint64(b[1:], uint64(n))
	return b
}

func download(proxy, tgt string, n int64) (time.Duration, error) {
	c, err := socksDial(proxy, tgt)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	t0 := time.Now()
	_, _ = c.Write(req('D', n))
	got, err := io.Copy(io.Discard, c)
	if got != n {
		return 0, fmt.Errorf("short download %d/%d: %v", got, n, err)
	}
	return time.Since(t0), nil
}

func upload(proxy, tgt string, n int64) (time.Duration, error) {
	c, err := socksDial(proxy, tgt)
	if err != nil {
		return 0, err
	}
	defer c.Close()
	t0 := time.Now()
	_, _ = c.Write(req('U', n))
	buf := make([]byte, 64*1024)
	for left := n; left > 0; {
		m := min(left, int64(len(buf)))
		if _, err := c.Write(buf[:m]); err != nil {
			return 0, err
		}
		left -= m
	}
	var ack [1]byte
	if _, err := io.ReadFull(c, ack[:]); err != nil {
		return 0, err
	}
	return time.Since(t0), nil
}

func mbps(n int64, d time.Duration) float64 { return float64(n) * 8 / d.Seconds() / 1e6 }

func run(proxy, tgt string) {
	const single = 1 << 30
	// warmup
	_, _ = download(proxy, tgt, 32<<20)

	d, err := download(proxy, tgt, single)
	check(err)
	fmt.Printf("download_1x_mbps %.0f\n", mbps(single, d))

	d, err = upload(proxy, tgt, single)
	check(err)
	fmt.Printf("upload_1x_mbps %.0f\n", mbps(single, d))

	const par, each = 8, 128 << 20
	var wg sync.WaitGroup
	t0 := time.Now()
	errs := make(chan error, par)
	for i := 0; i < par; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := download(proxy, tgt, each); errs <- e }()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		check(e)
	}
	fmt.Printf("download_8x_mbps %.0f\n", mbps(par*each, time.Since(t0)))

	// latency: echo ping-pong 64B on one connection
	c, err := socksDial(proxy, tgt)
	check(err)
	_, _ = c.Write(req('E', 0))
	msg := make([]byte, 64)
	var lat []time.Duration
	for i := 0; i < 2000; i++ {
		t := time.Now()
		_, _ = c.Write(msg)
		if _, err := io.ReadFull(c, msg); err != nil {
			check(err)
		}
		lat = append(lat, time.Since(t))
	}
	c.Close()
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	fmt.Printf("echo_rtt_p50_us %d\n", lat[len(lat)/2].Microseconds())
	fmt.Printf("echo_rtt_p99_us %d\n", lat[len(lat)*99/100].Microseconds())

	// connection setup: connect + 1-byte echo, sequential
	var cs []time.Duration
	for i := 0; i < 300; i++ {
		t := time.Now()
		c, err := socksDial(proxy, tgt)
		check(err)
		_, _ = c.Write(append(req('E', 0), 'x'))
		var b [1]byte
		_, err = io.ReadFull(c, b[:])
		check(err)
		cs = append(cs, time.Since(t))
		c.Close()
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i] < cs[j] })
	fmt.Printf("connect_p50_us %d\n", cs[len(cs)/2].Microseconds())

	// many concurrent idle-ish connections to measure memory
	var conns []net.Conn
	for i := 0; i < 500; i++ {
		c, err := socksDial(proxy, tgt)
		check(err)
		_, _ = c.Write(append(req('E', 0), 'x'))
		var b [1]byte
		_, _ = io.ReadFull(c, b[:])
		conns = append(conns, c)
	}
	fmt.Println("idle_conns_open 500")
	if f := os.Getenv("HOLD_SIGNAL"); f != "" {
		_ = os.WriteFile(f, []byte("1"), 0o644)
		time.Sleep(3 * time.Second)
	}
	for _, c := range conns {
		c.Close()
	}
}

func check(err error) {
	if err != nil {
		fmt.Println("ERROR", err)
		os.Exit(1)
	}
}

type chunk struct {
	b  []byte
	at time.Time
}

func delayProxy(listen, target string, d time.Duration) {
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		panic(err)
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			continue
		}
		go func(c net.Conn) {
			u, err := net.Dial("tcp", target)
			if err != nil {
				c.Close()
				return
			}
			go pump(c, u, d)
			pump(u, c, d)
		}(c)
	}
}

// pump forwards src->dst delaying every chunk by d (64 MiB in flight max).
func pump(src, dst net.Conn, d time.Duration) {
	q := make(chan chunk, 8192)
	go func() {
		for ch := range q {
			if w := time.Until(ch.at); w > 0 {
				time.Sleep(w)
			}
			if _, err := dst.Write(ch.b); err != nil {
				break
			}
		}
		dst.Close()
	}()
	for {
		b := make([]byte, 8192)
		n, err := src.Read(b)
		if n > 0 {
			q <- chunk{b[:n], time.Now().Add(d)}
		}
		if err != nil {
			close(q)
			return
		}
	}
}
