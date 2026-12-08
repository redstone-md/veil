// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

//go:build cgo

package main

/*
#include <stdint.h>
#include <stdlib.h>

// The VeilError codes these exports return (veil.h).
typedef enum {
    VEIL_DEVICE_OK                  = 0,
    VEIL_DEVICE_ERR_INVALID_CONFIG  = -1,
    VEIL_DEVICE_ERR_NOT_RUNNING     = -4,
    VEIL_DEVICE_ERR_ALREADY_RUNNING = -5,
    VEIL_DEVICE_ERR_BAD_HANDLE      = -6,
    VEIL_DEVICE_ERR_INTERNAL        = -99
} VeilDeviceError;
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redstone-md/veil/core/internal/client"
	"github.com/redstone-md/veil/core/internal/control"
)

// controlTimeout bounds veil_list_devices and veil_remove_device.
const controlTimeout = 15 * time.Second

// deviceJSON is the veil_set_device payload: the platform's identifier
// for this device, which core hashes with the user's key before it
// leaves, and the name the user's device list shows.
type deviceJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// veil_set_device — name the device the handle's handshakes announce,
// before veil_start. device_json is {"id":"<platform id>","name":"..."};
// an empty id is refused.
//
//export veil_set_device
func veil_set_device(handle C.uint64_t, deviceJSONPtr *C.char) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_DEVICE_ERR_BAD_HANDLE, "set device", errBadHandle)
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.running.Load() {
		return fail(C.VEIL_DEVICE_ERR_ALREADY_RUNNING, "set device", errRunning)
	}
	if err := inst.setDevice(C.GoString(deviceJSONPtr)); err != nil {
		return fail(C.VEIL_DEVICE_ERR_INVALID_CONFIG, "set device", err)
	}
	return C.VEIL_DEVICE_OK
}

// setDevice backs veil_set_device; the caller holds mu.
func (inst *instance) setDevice(payload string) error {
	var d deviceJSON
	if err := json.Unmarshal([]byte(payload), &d); err != nil {
		return fmt.Errorf("device payload: %w", err)
	}
	if d.ID == "" {
		return errors.New("device payload: empty id")
	}
	inst.device = &d
	return nil
}

// veil_list_devices — the user's devices as a JSON array of {id, name,
// last_seen, current}, asked of the connected node; NULL on failure, with
// veil_last_error saying why. Caller MUST free with veil_free_string.
//
//export veil_list_devices
func veil_list_devices(handle C.uint64_t) *C.char {
	inst := lookup(uint64(handle))
	if inst == nil {
		fail(C.VEIL_DEVICE_ERR_BAD_HANDLE, "list devices", errBadHandle)
		return nil
	}
	list, err := inst.devicesJSON()
	if err != nil {
		fail(listFailureCode(err), "list devices", err)
		return nil
	}
	return C.CString(list)
}

// listFailureCode is the VeilError code of a failed device request.
func listFailureCode(err error) C.int {
	if errors.Is(err, client.ErrNotConnected) {
		return C.VEIL_DEVICE_ERR_NOT_RUNNING
	}
	return C.VEIL_DEVICE_ERR_INTERNAL
}

// devicesJSON backs veil_list_devices.
func (inst *instance) devicesJSON() (string, error) {
	cli := inst.client()
	if cli == nil {
		return "", client.ErrNotConnected
	}
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	list, err := cli.Devices(ctx)
	if err != nil {
		return "", err
	}
	if list == nil {
		list = []control.DeviceInfo{}
	}
	b, err := json.Marshal(list)
	return string(b), err
}

// veil_remove_device — free the slot of the user's device id (as listed
// by veil_list_devices). Removing this device signs it out: the session
// ends and does not reconnect. Removing another device from a session
// the device limit kept to managing devices reconnects it at once.
//
//export veil_remove_device
func veil_remove_device(handle C.uint64_t, id *C.char) C.int {
	inst := lookup(uint64(handle))
	if inst == nil {
		return fail(C.VEIL_DEVICE_ERR_BAD_HANDLE, "remove device", errBadHandle)
	}
	cli := inst.client()
	if cli == nil {
		return fail(C.VEIL_DEVICE_ERR_NOT_RUNNING, "remove device", client.ErrNotConnected)
	}
	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()
	if err := cli.RemoveDevice(ctx, C.GoString(id)); err != nil {
		return fail(listFailureCode(err), "remove device", err)
	}
	return C.VEIL_DEVICE_OK
}

// client returns the handle's client, nil before its first veil_start.
func (inst *instance) client() *client.Client {
	inst.mu.Lock()
	defer inst.mu.Unlock()
	return inst.cli
}
