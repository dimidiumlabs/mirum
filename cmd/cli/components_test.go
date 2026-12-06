// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dimidiumlabs.io/mirum/internal/component"
	ct "dimidiumlabs.io/mirum/internal/component/componenttest"
	"dimidiumlabs.io/mirum/internal/config"
)

type componentsResult struct {
	Changed    bool `json:"changed"`
	Components []struct {
		component.Entry
		Status string `json:"status"`
	} `json:"components"`
}

type componentsFixture struct {
	mirror   *ct.Mirror
	config   string
	file     string
	archives string
}

func newComponentsFixture(t *testing.T) *componentsFixture {
	t.Helper()
	f := &componentsFixture{mirror: ct.NewMirror(t, config.Version)}
	for _, identity := range []component.Identity{
		{Kind: "monitor", Name: "monitor", OS: "linux", Arch: "amd64", ABI: "any"},
		{Kind: "provider", Name: "github", OS: "linux", Arch: "amd64", ABI: "gnu"},
		{Kind: "provider", Name: "github", OS: "linux", Arch: "amd64", ABI: "musl"},
		{Kind: "monitor", Name: "monitor", OS: "darwin", Arch: "arm64", ABI: "any"},
		{Kind: "controller", Name: "controller", OS: "linux", Arch: "amd64", ABI: "any"},
	} {
		programs := map[string]string{"monitor": "mirum-monitor"}
		if identity.Kind == "provider" {
			programs = map[string]string{"queue": "mirum-github-queue", "worker": "mirum-github-worker"}
		} else if identity.Kind == "controller" {
			programs = nil
		}
		f.mirror.Add(t, identity, ct.Entries(t, identity, config.Version, programs))
	}
	f.mirror.Publish(t)
	root := t.TempDir()
	f.config = filepath.Join(root, "etc", "daemon.json")
	f.file = filepath.Join(root, "etc", "components.json")
	f.archives = filepath.Join(root, "archives")
	document, err := json.Marshal(map[string]any{
		"instanceId": "test",
		"components": map[string]string{"file": f.file, "mirror": f.mirror.Root, "signingKey": f.mirror.Fingerprint},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(f.config), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.config, document, 0644); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *componentsFixture) run(t *testing.T, args ...string) (componentsResult, error) {
	t.Helper()
	cmd := newCommand()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(append([]string{"components", args[0], "--config", f.config, "--json"}, args[1:]...))
	err := cmd.Execute()
	var result componentsResult
	if err == nil || args[0] == "verify" {
		if decodeErr := json.Unmarshal(out.Bytes(), &result); decodeErr != nil && err == nil {
			t.Fatalf("%v: %v\n%s", args, decodeErr, out.String())
		}
	}
	return result, err
}

func (f *componentsFixture) install(t *testing.T, args ...string) componentsResult {
	t.Helper()
	result, err := f.run(t, append([]string{"install", "--archives", f.archives, "--os", "linux", "--arch", "amd64"}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func statuses(result componentsResult) string {
	var parts []string
	for _, c := range result.Components {
		parts = append(parts, c.Slug()+"/"+c.ABI+"="+c.Status)
	}
	return strings.Join(parts, " ")
}

func TestComponentsInstall(t *testing.T) {
	f := newComponentsFixture(t)
	result := f.install(t)
	if !result.Changed || statuses(result) != "monitor/any=installed provider-github/gnu=installed provider-github/musl=installed" {
		t.Fatalf("first install: %+v", result)
	}
	file, err := component.Load(f.file, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Components) != 3 || !filepath.IsAbs(file.Components[0].Archive) {
		t.Fatalf("components file: %+v", file.Components)
	}
	if result := f.install(t); result.Changed || statuses(result) != "monitor/any=unchanged provider-github/gnu=unchanged provider-github/musl=unchanged" {
		t.Fatalf("repeated install: %+v", result)
	}
	if result := f.install(t, "--abi", "gnu", "provider-github"); result.Changed || statuses(result) != "provider-github/gnu=unchanged" {
		t.Fatalf("filtered install: %+v", result)
	}
	if result, err := f.run(t, "list"); err != nil || len(result.Components) != 3 {
		t.Fatalf("list: %+v %v", result, err)
	}
	if _, err := f.run(t, "verify"); err != nil {
		t.Fatal(err)
	}

	// A damaged archive fails verification and is replaced by install.
	monitor := filepath.Join(f.archives, ct.Filename(file.Components[0].Identity, config.Version))
	if err := os.WriteFile(monitor, []byte("damaged"), 0644); err != nil {
		t.Fatal(err)
	}
	if result, err := f.run(t, "verify"); err == nil || statuses(result) != "monitor/any=failed provider-github/gnu=verified provider-github/musl=verified" {
		t.Fatalf("verify damaged: %+v %v", result, err)
	}
	if result := f.install(t, "monitor"); !result.Changed || statuses(result) != "monitor/any=repaired" {
		t.Fatalf("repair: %+v", result)
	}

	result, err = f.run(t, "remove", "--os", "linux", "--arch", "amd64", "--abi", "musl")
	if err != nil || !result.Changed || statuses(result) != "provider-github/musl=removed" {
		t.Fatalf("remove: %+v %v", result, err)
	}
	if _, err := os.Stat(result.Components[0].Archive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed archive remains: %v", err)
	}
	if file, err := component.Load(f.file, false); err != nil || len(file.Components) != 2 {
		t.Fatalf("after remove: %+v %v", file, err)
	}
}

func TestComponentsInstallErrors(t *testing.T) {
	f := newComponentsFixture(t)
	_, otherFingerprint := ct.NewKey(t)
	for name, args := range map[string][]string{
		"unknown component":  {"--os", "linux", "--arch", "amd64", "provider-forgejo"},
		"controller":         {"--os", "linux", "--arch", "amd64", "controller"},
		"unpublished":        {"--os", "windows", "--arch", "amd64"},
		"missing platform":   {"--os", "linux"},
		"other signing key":  {"--os", "linux", "--arch", "amd64", "--signing-key", otherFingerprint},
		"relative mirror":    {"--os", "linux", "--arch", "amd64", "--mirror", "mirror"},
		"unpublished abi":    {"--os", "darwin", "--arch", "arm64", "--abi", "gnu"},
		"unexpected version": {"--os", "linux", "--arch", "amd64", "--mirror", t.TempDir()},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.run(t, append([]string{"install", "--archives", f.archives}, args...)...); err == nil {
				t.Fatal("install succeeded")
			}
		})
	}
	if _, err := os.Stat(f.file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed installs wrote the components file: %v", err)
	}
}
