// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package host_test

import (
	"os"
	"strings"
	"testing"

	"github.com/ironcore-dev/libvirt-provider/internal/host"
)

// setupPaths creates the full provider directory layout the way startup does:
// PathsAt (root, images, machines) plus the machine store dir created by the
// store initialization.
func setupPaths(t *testing.T) host.Paths {
	t.Helper()
	paths, err := host.PathsAt(t.TempDir())
	if err != nil {
		t.Fatalf("failed to create paths: %v", err)
	}
	if err := os.MkdirAll(paths.MachineStoreDir(), 0o755); err != nil {
		t.Fatalf("failed to create machine store dir: %v", err)
	}
	return paths
}

func TestCheckWritableSucceedsOnHealthyLayout(t *testing.T) {
	paths := setupPaths(t)
	if err := host.CheckWritable(paths); err != nil {
		t.Errorf("expected no error on healthy layout, got: %v", err)
	}
}

func TestCheckWritableFailsOnMissingStoreDir(t *testing.T) {
	paths, err := host.PathsAt(t.TempDir())
	if err != nil {
		t.Fatalf("failed to create paths: %v", err)
	}

	err = host.CheckWritable(paths)
	if err == nil {
		t.Fatal("expected error for missing machine store dir, got nil")
	}
	if !strings.Contains(err.Error(), paths.MachineStoreDir()) {
		t.Errorf("expected error to name %s, got: %v", paths.MachineStoreDir(), err)
	}
}

func TestCheckWritableFailsOnUnwritableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permission-based checks do not affect root")
	}

	paths := setupPaths(t)

	target := paths.MachinesDir()
	if err := os.Chmod(target, 0o555); err != nil {
		t.Fatalf("failed to poison dir: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(target, 0o755); err != nil {
			t.Errorf("failed to restore dir permissions: %v", err)
		}
	})

	err := host.CheckWritable(paths)
	if err == nil {
		t.Fatal("expected error for unwritable machines dir, got nil")
	}
	if !strings.Contains(err.Error(), target) {
		t.Errorf("expected error to name %s, got: %v", target, err)
	}
}
