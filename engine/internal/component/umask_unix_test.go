// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

//go:build unix

package component_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	. "dimidiumlabs.io/mirum/engine/internal/component"
	ct "dimidiumlabs.io/mirum/engine/internal/component/componenttest"
)

// The daemon runs under UMask=0077, yet space users must read what it unpacks.
func TestExtractIgnoresUmask(t *testing.T) {
	path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", driverEntries(t))
	old := syscall.Umask(0077)
	defer syscall.Umask(old)
	root := filepath.Join(t.TempDir(), "unpacked")
	dest, err := Extract(path, sha, root, []string{"worker"}, 0755, -1)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{
		root: 0755,
		dest: 0755,
		filepath.Join(dest, "worker", "externals"):           0755,
		filepath.Join(dest, "worker", "externals", "data"):   0644,
		filepath.Join(dest, "worker", "mirum-github-worker"): 0755,
	} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s mode=%v, want %v", name, info.Mode().Perm(), want)
		}
	}
}
