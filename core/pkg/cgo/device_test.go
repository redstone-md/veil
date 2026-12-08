// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

import (
	"errors"
	"testing"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/config"
)

// TestSetDeviceRejectsEmptyID: a device needs the platform's ID; one
// without is an error and leaves the handle with no device.
func TestSetDeviceRejectsEmptyID(t *testing.T) {
	var inst instance
	for _, payload := range []string{`{"id":"","name":"Pixel 8"}`, `{"name":"Pixel 8"}`, `not json`} {
		if err := inst.setDevice(payload); err == nil {
			t.Errorf("%s: accepted", payload)
		}
	}
	if inst.device != nil {
		t.Fatalf("device set to %+v", inst.device)
	}
	if err := inst.setDevice(`{"id":"a1b2","name":"Pixel 8 · Android 15 · Veil 0.6.0"}`); err != nil {
		t.Fatal(err)
	}
	if *inst.device != (deviceJSON{ID: "a1b2", Name: "Pixel 8 · Android 15 · Veil 0.6.0"}) {
		t.Errorf("device = %+v", inst.device)
	}
}

// A handle that is not connected has no device list to give.
func TestListDevicesNeedsASession(t *testing.T) {
	inst := instance{cfg: &config.ClientConfig{}}
	if _, err := inst.devicesJSON(); !errors.Is(err, client.ErrNotConnected) {
		t.Errorf("no client: %v", err)
	}
	inst.cli = client.New(inst.cfg, nil, nil)
	if _, err := inst.devicesJSON(); !errors.Is(err, client.ErrNotConnected) {
		t.Errorf("no session: %v", err)
	}
}

// A failure keeps its code with its text, so callers of the exports that
// return NULL can tell "no session" from a node that did not answer.
func TestLastErrorKeepsItsCode(t *testing.T) {
	defer clearLastError()
	fail(-4, "list devices", client.ErrNotConnected)
	if lastError() != "not connected" || lastErrorCode() != -4 {
		t.Errorf("last error %q, code %d", lastError(), lastErrorCode())
	}
	setLastError(errors.New("session ended"))
	if lastErrorCode() != -99 {
		t.Errorf("a failure without a code has code %d, want VEIL_ERR_INTERNAL", lastErrorCode())
	}
	clearLastError()
	if lastErrorCode() != 0 {
		t.Errorf("no failure has code %d, want VEIL_OK", lastErrorCode())
	}
	if got := deviceFailureCode(client.ErrNotConnected); got != -4 {
		t.Errorf("listing without a session fails with %d, want VEIL_ERR_NOT_RUNNING", got)
	}
}
