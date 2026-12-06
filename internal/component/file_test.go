// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "dimidiumlabs.io/mirum/internal/component"
)

func TestFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "etc", "components.json")
	if _, err := Load(path, false); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("daemon load of a missing file: %v", err)
	}
	f, err := Load(path, true)
	if err != nil || len(f.Components) != 0 {
		t.Fatalf("installer load of a missing file: %+v %v", f, err)
	}
	monitor := Entry{Identity: Identity{Kind: "monitor", Name: "monitor", OS: "linux", Arch: "amd64", ABI: "any"}, SHA256: strings.Repeat("a", 64), Archive: "archives/monitor.tar.gz"}
	provider := Entry{Identity: testProvider, SHA256: strings.Repeat("b", 64), Archive: filepath.Join(dir, "var", "provider.tar.gz")}
	f.Put(provider)
	f.Put(monitor)
	monitor.SHA256 = strings.Repeat("c", 64)
	f.Put(monitor)
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Components) != 2 || loaded.Components[0] != monitor || loaded.Components[1] != provider {
		t.Fatalf("components=%+v", loaded.Components)
	}
	if got := loaded.ArchivePath(monitor); got != filepath.Join(filepath.Dir(path), "archives", "monitor.tar.gz") {
		t.Fatalf("relative archive=%q", got)
	}
	if got := loaded.ArchivePath(provider); got != provider.Archive {
		t.Fatalf("absolute archive=%q", got)
	}

	controller := `{"kind":"controller","name":"controller","os":"linux","arch":"amd64","abi":"any","sha256":"` + strings.Repeat("a", 64) + `","archive":"a"}`
	entry := `{"kind":"monitor","name":"monitor","os":"linux","arch":"amd64","abi":"any","sha256":"` + strings.Repeat("a", 64) + `","archive":"a"}`
	for name, document := range map[string]string{
		"controller": `{"components":[` + controller + `]}`,
		"duplicate":  `{"components":[` + entry + `,` + entry + `]}`,
		"checksum":   `{"components":[` + strings.Replace(entry, strings.Repeat("a", 64), "A", 1) + `]}`,
		"unknown":    `{"components":[],"mirror":"x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(document), 0644); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path, false); err == nil {
				t.Fatal("invalid components file was accepted")
			}
		})
	}
}

func TestSettingsResolve(t *testing.T) {
	daemon := filepath.Join("etc", "mirum", "daemon.json")
	s := Settings{}.Resolve(daemon)
	if s.File != filepath.Join("etc", "mirum", "components.json") {
		t.Fatalf("file=%q", s.File)
	}
	custom := Settings{File: "/srv/components.json", Mirror: "https://mirror.example", SigningKey: "ABCD"}
	if got := custom.Resolve(daemon); got != custom {
		t.Fatalf("overrides lost: %+v", got)
	}
}
