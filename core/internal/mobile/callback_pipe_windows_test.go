// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package mobile

import (
	"context"
	"testing"

	"github.com/redstone-md/veil/core/internal/config"
)

// TestCallbackPipeRoutesFlowsByTheClientRules: the Wintun pipe routes
// each flow like the TUN fd pipe does.
func TestCallbackPipeRoutesFlowsByTheClientRules(t *testing.T) {
	dials := make(chan directDial, 4)
	cli := startOfflineClient(t, config.DirectRules{DirectCIDRs: []string{"192.0.2.0/24"}}, dials)
	apps := newAppStack(t)
	pipe, err := attachCallback(func(p []byte, _ int) { apps.deliver(p) }, newSessionDialer(cli), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipe.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go apps.feed(ctx, func(p []byte) { pipe.Ingest(p, 4) })
	assertRoutesByTheClientRules(t, apps, dials)
}
