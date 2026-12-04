// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
	"github.com/redstone-md/veil/core/internal/crypto"
	"github.com/redstone-md/veil/core/internal/sharelink"
)

// TestCreateErrorIsKept: the reason a config is rejected reaches the
// host through veil_last_error and the journal.
func TestCreateErrorIsKept(t *testing.T) {
	if _, err := create(`{"servers": []`); err == nil {
		t.Fatal("create accepted a truncated config")
	}
	got := lastError()
	if got == "" {
		t.Fatal("no last error after a rejected config")
	}
	if !strings.Contains(journal.Snapshot(), got) {
		t.Fatalf("journal misses %q:\n%s", got, journal.Snapshot())
	}
}

// TestSessionEndingOnItsOwnIsReported: a session whose Run gives up
// stops running and leaves its reason in veil_last_error, so the host
// can tear the tunnel down and say why.
func TestSessionEndingOnItsOwnIsReported(t *testing.T) {
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := json.Marshal(&config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "127.0.0.1:1"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(server.Public),
		StaticKeyInlineB64: "AAAA", // decodes, but is no key
		SOCKS5Listen:       "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := create(string(cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer drop(h)
	inst := lookup(h)
	inst.cli = client.New(inst.cfg, inst.logger, nil)
	inst.running.Store(true)
	inst.run(context.Background())

	if inst.running.Load() {
		t.Fatal("the session still counts as running")
	}
	if got := lastError(); !strings.Contains(got, "static key") {
		t.Fatalf("last error = %q, want the static key failure", got)
	}
}

// TestHostTextHidesAddresses: the failure text hosts get, core's
// retry errors and veil_last_error, names no address. Hosts show it
// and write it back into the journal through veil_log_message, which
// does not scrub.
func TestHostTextHidesAddresses(t *testing.T) {
	const addr = "127.0.0.1:1"
	_, dialErr := net.Dial("tcp", addr)
	if dialErr == nil {
		t.Skip("something listens on " + addr)
	}
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	user, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportReality, Addr: addr, SNI: "www.example.com"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(server.Public),
		StaticKeyInlineB64: base64.StdEncoding.EncodeToString(user.Private),
	}
	retryErr := make(chan string, 1)
	cli := client.New(cfg, logger, client.ListenerFunc(func(e client.Event) {
		if e.Type == client.EventError {
			select {
			case retryErr <- e.Message:
			default:
			}
		}
	}))
	cli.DisableSOCKS5()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = cli.Run(ctx); close(done) }()
	var message string
	select {
	case message = <-retryErr:
	case <-time.After(10 * time.Second):
		t.Fatal("no retry error")
	}
	cancel()
	<-done

	setLastError(fmt.Errorf("start: %w", dialErr))
	for name, text := range map[string]string{"retry error": message, "last error": lastError()} {
		if !strings.Contains(text, "refused") {
			t.Errorf("%s lost the failure: %q", name, text)
		}
		if strings.Contains(text, addr) {
			t.Errorf("%s names the address: %q", name, text)
		}
	}
}

// TestHostLinesJoinTheJournal: a line the host logs lands in the
// journal next to core's, marked as the host's and redacted like them.
func TestHostLinesJoinTheJournal(t *testing.T) {
	logHost("tunnel: start veil://c2VjcmV0")
	if snap := journal.Snapshot(); !strings.Contains(snap, `msg="tunnel: start veil://<redacted>" from=host`) {
		t.Fatalf("journal misses the host line:\n%s", snap)
	}
}

// TestJournalNeverHoldsKeyOrLink: a session created from a share
// link, run and failing to reach its server, leaves neither the link
// nor the private key in the snapshot or the file, even where code
// logs them outright.
func TestJournalNeverHoldsKeyOrLink(t *testing.T) {
	server, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	user, err := crypto.GenerateKeypair()
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(user.Private)
	link, err := sharelink.Encode(&config.ClientConfig{
		Servers:            []config.ClientServer{{Type: config.TransportQUIC, Addr: "127.0.0.1:1"}},
		ServerStaticKeyB64: crypto.EncodePublicKey(server.Public),
		StaticKeyInlineB64: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "veil.log")
	if err := journal.SetPath(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = journal.SetPath("") })

	// A link whose config does not validate still carries the key.
	badLink, err := sharelink.Encode(&config.ClientConfig{StaticKeyInlineB64: key})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := create(badLink); err == nil {
		t.Fatal("create accepted a link without servers")
	}
	if text := lastError(); strings.Contains(text, key) || strings.Contains(text, badLink) {
		t.Fatalf("last error echoes the link: %q", text)
	}

	h, err := create(link)
	if err != nil {
		t.Fatal(err)
	}
	defer drop(h)
	inst := lookup(h)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = client.New(inst.cfg, inst.logger, nil).Run(ctx)
	inst.logger.Warn("config "+link, "key", key, "link", link)

	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, out := range map[string]string{"snapshot": journal.Snapshot(), "file": string(file)} {
		if !strings.Contains(out, "client static key ready") {
			t.Fatalf("%s misses the session:\n%s", name, out)
		}
		for _, leak := range []string{key, strings.TrimPrefix(link, "veil://"), strings.TrimPrefix(badLink, "veil://")} {
			if strings.Contains(out, leak) {
				t.Errorf("%s leaks %.24q…:\n%s", name, leak, out)
			}
		}
	}
}
