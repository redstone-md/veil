// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package connect

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"strings"

	"github.com/google/uuid"

	"github.com/redstone-md/veil/core/internal/buildinfo"
)

// deviceFile holds the CLI's device ID, next to the client's key file.
const deviceFile = "veil-device-id"

// deviceID returns the device ID kept at path, made at random and kept
// (0600) on first use. When it cannot be read or kept, it returns a fresh
// ID that serves this run only, with the error.
func deviceID(path string) (string, error) {
	data, err := os.ReadFile(path)
	if id := strings.TrimSpace(string(data)); err == nil && id != "" {
		return id, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return uuid.NewString(), fmt.Errorf("read device ID: %w", err)
	}
	id := uuid.NewString()
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return id, fmt.Errorf("keep device ID: %w", err)
	}
	return id, nil
}

// deviceName is how the user's device list shows this CLI:
// "<hostname> · <OS> · veil CLI <version>".
func deviceName() string {
	name := fmt.Sprintf("%s · veil CLI %s", runtime.GOOS, buildinfo.Version)
	if host, err := os.Hostname(); err == nil && host != "" {
		name = host + " · " + name
	}
	return name
}
