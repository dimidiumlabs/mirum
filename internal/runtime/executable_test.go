// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package runtime

import (
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"testing"
)

func TestExecutablePath(t *testing.T) {
	dir := t.TempDir()
	name := "component"
	if goruntime.GOOS == "windows" {
		name += ".exe"
	}
	want := filepath.Join(dir, name)
	if err := os.WriteFile(want, []byte("test executable"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(filepath.Dir(dir))
	got, err := ExecutablePath(filepath.Join(filepath.Base(dir), name))
	if err != nil || !filepath.IsAbs(got) {
		t.Fatalf("ExecutablePath = %q, %v; want absolute path to %q", got, err, want)
	}
	actual, err := os.Stat(got)
	expected, statErr := os.Stat(want)
	if err != nil || statErr != nil || !os.SameFile(actual, expected) {
		t.Fatalf("ExecutablePath = %q; want the explicit file %q", got, want)
	}
	// A component present in PATH is still refused by bare name.
	t.Setenv("PATH", dir)
	if _, err := ExecutablePath(name); !errors.Is(err, os.ErrInvalid) {
		t.Fatalf("bare name: %v", err)
	}
	if _, err := ExecutablePath(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("missing executable was accepted")
	}
}
