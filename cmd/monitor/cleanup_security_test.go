// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"dimidiumlabs.io/mirum/internal/slot"
)

func cleanupTestDir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCleanupDoesNotTraverseSymlinkedSlotRoot(t *testing.T) {
	external := cleanupTestDir(t)
	if err := os.Mkdir(filepath.Join(external, "t"), 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(external, "t", "keep")
	if err := os.WriteFile(keep, []byte("outside slot"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(cleanupTestDir(t), "slt-test")
	if err := os.Symlink(external, root); err != nil {
		if runtime.GOOS == "windows" && os.IsPermission(err) {
			t.Skip("requires permission to create symbolic links")
		}
		t.Fatal(err)
	}
	env := slot.NewEnvSlot("slt-test", root, "", "pgroup")
	if err := env.ClearTmp(); err == nil {
		t.Fatal("expected error for symlinked slot root")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("cleanup traversed symlinked slot root and touched external storage: %v", err)
	}
}

func TestCleanupUnlinksFinalSymlinkWithoutFollowingIt(t *testing.T) {
	external := cleanupTestDir(t)
	keep := filepath.Join(external, "keep")
	if err := os.WriteFile(keep, []byte("outside slot"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := cleanupTestDir(t)
	env := slot.NewEnvSlot("slt-test", root, "", "pgroup")
	if err := os.Symlink(external, env.DirTemp()); err != nil {
		if runtime.GOOS == "windows" && os.IsPermission(err) {
			t.Skip("requires permission to create symbolic links")
		}
		t.Fatal(err)
	}
	if err := env.ClearTmp(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(env.DirTemp()); !os.IsNotExist(err) {
		t.Fatalf("final symlink remains: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("final symlink target was touched: %v", err)
	}
}
