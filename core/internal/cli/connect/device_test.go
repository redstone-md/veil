// Veil VPN
// Copyright 2026 Veil VPN Project Contributors
//
// Licensed under the Apache License, Version 2.0 (the "License");

package connect

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/uuid"
)

// The first run makes a random ID and keeps it, readable by the user only;
// later runs read it back.
func TestDeviceIDIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), deviceFile)
	first, err := deviceID(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uuid.Parse(first); err != nil {
		t.Errorf("ID %q is not a UUID: %v", first, err)
	}
	again, err := deviceID(path)
	if err != nil || again != first {
		t.Errorf("second run: %q, %v; want %q", again, err, first)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
}

// An ID that cannot be kept still serves this run.
func TestDeviceIDWithoutAPlaceToKeepIt(t *testing.T) {
	id, err := deviceID(filepath.Join(t.TempDir(), "missing", deviceFile))
	if err == nil {
		t.Error("no error for an ID that was not kept")
	}
	if _, perr := uuid.Parse(id); perr != nil {
		t.Errorf("ID %q for this run is not a UUID: %v", id, perr)
	}
}
