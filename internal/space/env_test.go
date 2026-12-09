// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package space

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func cleanupTestDir(t *testing.T) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func requireUnixPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires Unix permissions enforced for a non-root user")
	}
}

func TestPrepareRemovesReadOnlyOutputs(t *testing.T) {
	requireUnixPermissions(t)
	for _, mode := range []os.FileMode{0o555} {
		t.Run(mode.String(), func(t *testing.T) {
			root := cleanupTestDir(t)
			env := NewEnvSpace(root, "host", "pgroup")
			output := filepath.Join(env.DirSlots(), "old", "cache", "output")
			if err := os.MkdirAll(output, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(output, "private.rs"), []byte("generated"), 0o444); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(output, mode); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(output, 0o700) })
			if err := os.MkdirAll(env.DirCache(), 0o700); err != nil {
				t.Fatal(err)
			}
			kept := filepath.Join(env.DirCache(), "keep")
			if err := os.WriteFile(kept, []byte("space cache"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := env.Prepare(); err != nil {
				t.Fatalf("read-only slot must not prevent startup: %v", err)
			}
			if _, err := os.Stat(filepath.Join(env.DirSlots(), "old")); !os.IsNotExist(err) {
				t.Fatalf("old slot remains: %v", err)
			}
			if _, err := os.Stat(kept); err != nil {
				t.Fatalf("space cache was touched: %v", err)
			}
		})
	}
}

func TestCleanupReturnsUnopenableDirectoryError(t *testing.T) {
	requireUnixPermissions(t)
	env := NewEnvSpace(cleanupTestDir(t), "host", "pgroup")
	if err := os.Mkdir(env.DirSlots(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.DirSlots(), "keep"), []byte("unreadable"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(env.DirSlots(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(env.DirSlots(), 0o700) })
	if err := env.ClearSlots(); err == nil {
		t.Fatal("unopenable directory must return an error, not use path-based chmod")
	}
	info, err := os.Lstat(env.DirSlots())
	if err != nil || info.Mode().Perm() != 0 {
		t.Fatalf("unopenable directory was modified: %v, %v", info, err)
	}
}

func TestCleanupDoesNotChangeExternalLinks(t *testing.T) {
	requireUnixPermissions(t)
	external := cleanupTestDir(t)
	file := filepath.Join(external, "keep")
	if err := os.WriteFile(file, []byte("external cache"), 0o444); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	env := NewEnvSpace(cleanupTestDir(t), "host", "pgroup")
	output := filepath.Join(env.DirSlots(), "old", "cache")
	if err := os.MkdirAll(output, 0o700); err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(output, file)
	if err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{
		"symlink":  external,
		"relative": relative,
		"dangling": filepath.Join(external, "missing"),
		"internal": "hardlink",
	} {
		if err := os.Symlink(target, filepath.Join(output, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(file, filepath.Join(output, "hardlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(output, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(output, 0o700) })
	if err := env.ClearSlots(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(output); !os.IsNotExist(err) {
		t.Fatalf("slot was not removed: %v", err)
	}
	after, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || before.Mode() != after.Mode() {
		t.Fatal("external hardlink target identity or permissions changed")
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "external cache" {
		t.Fatalf("external cache changed: %q, %v", data, err)
	}
}

func TestCleanupReadOnlyFileAndMissingPath(t *testing.T) {
	env := NewEnvSpace(cleanupTestDir(t), "host", "pgroup")
	if err := os.WriteFile(env.DirCache(), []byte("read-only"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := env.ClearCache(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(env.DirCache()); !os.IsNotExist(err) {
		t.Fatalf("read-only file remains: %v", err)
	}
	if err := env.ClearCache(); err != nil {
		t.Fatalf("missing path: %v", err)
	}
}

func TestCleanupDoesNotRepairSymlinkTarget(t *testing.T) {
	requireUnixPermissions(t)
	external := cleanupTestDir(t)
	file := filepath.Join(external, "keep")
	if err := os.WriteFile(file, []byte("external"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(external, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(external, 0o700) })
	root := cleanupTestDir(t)
	env := NewEnvSpace(root, "host", "pgroup")
	if err := os.Symlink(external, env.DirSlots()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	if err := env.ClearSlots(); err == nil {
		t.Fatal("expected deletion error when cleanup parent is not writable")
	}
	info, err := os.Stat(external)
	if err != nil || info.Mode().Perm() != 0o555 {
		t.Fatalf("external directory changed: %v, %v", info, err)
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "external" {
		t.Fatalf("external file changed: %q, %v", data, err)
	}
}

func TestPrepareLogsUnremovableCleanupAndContinues(t *testing.T) {
	requireUnixPermissions(t)
	root := cleanupTestDir(t)
	env := NewEnvSpace(root, "host", "pgroup")
	for _, path := range []string{env.DirTemp(), env.DirCache(), env.DirSlots(), env.DirLogJobs()} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// The parent is outside each cleanup target. Do not chmod it to remove
	// the targets: leave them in place, log the failure, and keep preparing.
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o700) })
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	cleanupErr := env.Clear(true)
	if cleanupErr == nil || !strings.Contains(cleanupErr.Error(), env.DirTemp()) || !strings.Contains(cleanupErr.Error(), env.DirSlots()) || !strings.Contains(cleanupErr.Error(), env.DirCache()) {
		t.Fatalf("cleanup must return all failures: %v", cleanupErr)
	}
	if logs.Len() != 0 {
		t.Fatalf("low-level cleanup must not log: %s", logs.String())
	}
	if err := env.Prepare(); err != nil {
		t.Fatalf("unremovable cleanup must not stop preparation: %v", err)
	}
	if !strings.Contains(logs.String(), "level=WARN") || !strings.Contains(logs.String(), env.DirSlots()) {
		t.Fatalf("missing cleanup warning with the affected path: %s", logs.String())
	}
	info, err := os.Stat(root)
	if err != nil || info.Mode().Perm() != 0o555 {
		t.Fatalf("parent outside cleanup target was modified: %v, %v", info, err)
	}
}
