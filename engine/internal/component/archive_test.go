// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	. "dimidiumlabs.io/mirum/engine/internal/component"
	ct "dimidiumlabs.io/mirum/engine/internal/component/componenttest"
	"github.com/bazelbuild/rules_go/go/runfiles"
)

var engineArchive = flag.String("engine", "", "engine archive built by component()")

// Exercise the build-time manifest writer against the runtime protocol check.
func TestBuiltArchive(t *testing.T) {
	path, err := runfiles.Rlocation(*engineArchive)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	manifest, err := Inspect(path, sha)
	if err != nil {
		t.Fatal(err)
	}
	parts := []string{"cli", "daemon"}
	dir, err := Extract(path, sha, t.TempDir(), parts, 0755, -1)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range parts {
		if _, err := os.Stat(filepath.Join(dir, part, manifest.Parts[part].Command[0])); err != nil {
			t.Error(err)
		}
	}
}

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(ct.Manifest(t, testDriver, testVersion, map[string][]string{
		"queue": {"main", "-flag"},
	})))
	if err != nil {
		t.Fatal(err)
	}
	if m.Identity != testDriver || !slices.Equal(m.Parts["queue"].Command, []string{"main", "-flag"}) {
		t.Fatalf("manifest=%+v", m)
	}
	for name, document := range map[string]string{
		"absolute command":     ct.Manifest(t, testDriver, testVersion, map[string][]string{"queue": {"/x"}}),
		"escaping command":     ct.Manifest(t, testDriver, testVersion, map[string][]string{"queue": {"../x"}}),
		"directory command":    ct.Manifest(t, testDriver, testVersion, map[string][]string{"queue": {"."}}),
		"empty command":        ct.Manifest(t, testDriver, testVersion, map[string][]string{"queue": {}}),
		"incompatible driver":  strings.Replace(ct.Manifest(t, testDriver, testVersion, nil), `"protocol":1`, `"protocol":2`, 1),
		"incompatible monitor": strings.Replace(ct.Manifest(t, Identity{Kind: "monitor", Name: "monitor", OS: "linux", Arch: "amd64", ABI: "any"}, testVersion, nil), `"protocol":1`, `"protocol":2`, 1),
		"bad version":          ct.Manifest(t, testDriver, "latest", nil),
		"monitor abi":          ct.Manifest(t, Identity{Kind: "monitor", Name: "monitor", OS: "darwin", Arch: "arm64", ABI: "gnu"}, testVersion, nil),
		"unknown part member":  strings.Replace(ct.Manifest(t, testDriver, testVersion, map[string][]string{"queue": {"q"}}), `"command"`, `"env":1,"command"`, 1),
		"schema":               strings.Replace(ct.Manifest(t, testDriver, testVersion, nil), `"schemaVersion":1`, `"schemaVersion":2`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseManifest([]byte(document)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestCheck(t *testing.T) {
	path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", driverEntries(t))
	entry := Entry{Identity: testDriver, SHA256: sha}
	release := Release{Product: "mirum", Version: testVersion, Commit: "0123"}
	if _, err := Check(path, entry, &release); err != nil {
		t.Fatal(err)
	}
	other := entry
	other.ABI = "musl"
	tampered := entry
	tampered.SHA256 = strings.Repeat("0", 64)
	for name, test := range map[string]struct {
		entry   Entry
		release Release
	}{
		"identity": {other, release},
		"version":  {entry, Release{Product: "mirum", Version: "1.2.4", Commit: "0123"}},
		"product":  {entry, Release{Product: "acme", Version: testVersion, Commit: "0123"}},
		"commit":   {entry, Release{Product: "mirum", Version: testVersion, Commit: "4567"}},
		"checksum": {tampered, release},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Check(path, test.entry, &test.release); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err=%v", err)
			}
		})
	}
	missing, sha := ct.WriteArchive(t, t.TempDir(), "empty.tar.gz", []ct.Entry{ct.Dir("./")})
	if _, err := Inspect(missing, sha); !errors.Is(err, ErrInvalid) {
		t.Fatalf("archive without manifest: %v", err)
	}
}

func TestInvalidParts(t *testing.T) {
	entries := driverEntries(t)
	missing := entries[:len(entries)-1]
	for name, invalid := range map[string][]ct.Entry{
		"missing":     missing,
		"duplicate":   append(entries, entries[len(entries)-1]),
		"invalid tar": append(slices.Clone(missing), ct.File("worker.tar", "bad", 0644)),
	} {
		t.Run(name, func(t *testing.T) {
			path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", invalid)
			if _, err := Inspect(path, sha); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestExtract(t *testing.T) {
	path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", driverEntries(t))
	root := t.TempDir()
	dest, err := Extract(path, sha, root, []string{"worker"}, 0o755, -1)
	if err != nil {
		t.Fatal(err)
	}
	if dest != filepath.Join(root, sha) {
		t.Fatalf("dest=%q", dest)
	}
	if _, err := os.Stat(filepath.Join(dest, "queue")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unrequested part extracted: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dest, "worker/externals/link"))
	if err != nil || string(data) != "data" {
		t.Fatalf("link=%q err=%v", data, err)
	}
	if runtime.GOOS != "windows" {
		for name, want := range map[string]os.FileMode{
			"worker/main":           0o755,
			"worker/externals/data": 0o644,
			".":                     0o755 | os.ModeDir,
		} {
			info, err := os.Stat(filepath.Join(dest, name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode() != want {
				t.Errorf("%s mode=%v, want %v", name, info.Mode(), want)
			}
		}
	}
	// A completed directory is reused without reading the archive again.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if again, err := Extract(path, sha, root, []string{"worker"}, 0o755, -1); err != nil || again != dest {
		t.Fatalf("reuse: %q %v", again, err)
	}
}

func TestExtractRejectsUnsafeArchives(t *testing.T) {
	for name, entry := range map[string]ct.Entry{
		"parent":         ct.File("../escape", "x", 0o644),
		"absolute":       ct.File("/escape", "x", 0o644),
		"escaping link":  ct.Symlink("link", "../queue/main"),
		"absolute link":  ct.Symlink("link", "/etc/passwd"),
		"hard link":      {Header: tar.Header{Name: "hard", Typeflag: tar.TypeLink, Linkname: "data"}},
		"device":         {Header: tar.Header{Name: "device", Typeflag: tar.TypeChar}},
		"duplicate file": ct.File("main", "again", 0o755),
	} {
		t.Run(name, func(t *testing.T) {
			entries := driverEntries(t, entry)
			path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", entries)
			root := t.TempDir()
			if _, err := Extract(path, sha, root, []string{"worker"}, 0o755, -1); err == nil {
				t.Fatal("unsafe archive was extracted")
			}
			left, err := os.ReadDir(root)
			if err != nil || len(left) != 0 {
				t.Fatalf("left %v, err=%v", left, err)
			}
		})
	}
	t.Run("link through directory link", func(t *testing.T) {
		entries := driverEntries(t, ct.Symlink("dir", "externals"), ct.File("dir/main", "x", 0o644))
		path, sha := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", entries)
		if _, err := Extract(path, sha, t.TempDir(), []string{"worker"}, 0o755, -1); err == nil {
			t.Fatal("write through a directory link was accepted")
		}
	})
	t.Run("checksum", func(t *testing.T) {
		path, _ := ct.WriteArchive(t, t.TempDir(), "driver.tar.gz", driverEntries(t))
		root := t.TempDir()
		sha := strings.Repeat("0", 64)
		if _, err := Extract(path, sha, root, []string{"worker"}, 0o755, -1); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err=%v", err)
		}
		if _, err := os.Stat(filepath.Join(root, sha)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("unverified directory exists: %v", err)
		}
	})
}

func TestPrune(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"keep", "old", ".interrupted-1"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := Prune(root, map[string]bool{"keep": true}); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(root)
	if err != nil || len(left) != 1 || left[0].Name() != "keep" {
		t.Fatalf("left %v err=%v", left, err)
	}
	if err := Prune(filepath.Join(root, "missing"), nil); err != nil {
		t.Fatal(err)
	}
}
