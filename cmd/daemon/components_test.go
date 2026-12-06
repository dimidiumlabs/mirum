// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"dimidiumlabs.io/mirum/internal/component"
	ct "dimidiumlabs.io/mirum/internal/component/componenttest"
	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/provider"
)

func hostIdentity(kind, name, abi string) component.Identity {
	if goruntime.GOOS != "linux" {
		abi = "any"
	}
	return component.Identity{Kind: kind, Name: name, OS: goruntime.GOOS, Arch: goruntime.GOARCH, ABI: abi}
}

// writeComponents records archives of the given identities in a components file.
func writeComponents(t *testing.T, version string, identities ...component.Identity) string {
	t.Helper()
	dir := t.TempDir()
	file, err := component.Load(filepath.Join(dir, "components.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, identity := range identities {
		programs := map[string]string{"monitor": "mirum-monitor"}
		if identity.Kind == "provider" {
			programs = map[string]string{"queue": "mirum-github-queue", "worker": "mirum-github-worker"}
		}
		name := ct.Filename(identity, version)
		_, sha := ct.WriteArchive(t, filepath.Join(dir, "archives"), name, ct.Entries(t, identity, version, programs))
		file.Put(component.Entry{Identity: identity, SHA256: sha, Archive: "archives/" + name})
	}
	if err := file.Save(); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "components.json")
}

func poolConfig(t *testing.T) *Config {
	t.Helper()
	var cfg Config
	if err := json.Unmarshal([]byte(poolConfigJSON), &cfg); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return &cfg
}

func TestPrepareComponents(t *testing.T) {
	cfg := poolConfig(t)
	monitor, github := hostIdentity("monitor", "monitor", "any"), hostIdentity("provider", "github", "gnu")
	path := writeComponents(t, mirumconfig.Version, monitor, github)
	installed, err := verifyComponents(cfg, path)
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	stale := filepath.Join(state, "unpacked", strings.Repeat("0", 64))
	if err := os.MkdirAll(stale, 0755); err != nil {
		t.Fatal(err)
	}
	host, err := prepareComponents(cfg, installed, state, -1)
	if err != nil {
		t.Fatal(err)
	}
	exe := ""
	if goruntime.GOOS == "windows" {
		exe = ".exe"
	}
	shas := map[component.Identity]string{}
	for _, c := range installed {
		shas[c.Identity] = c.SHA256
	}
	spaces := filepath.Join(state, "unpacked")
	if want := filepath.Join(spaces, shas[monitor], "monitor", "mirum-monitor"+exe); !slices.Equal(host.monitor, []string{want}) {
		t.Fatalf("monitor=%q, want %q", host.monitor, want)
	}
	if want := filepath.Join(state, "queue", shas[github], "queue", "mirum-github-queue"+exe); !slices.Equal(host.queues["github"], []string{want}) {
		t.Fatalf("queue=%q, want %q", host.queues["github"], want)
	}
	var worker provider.ProcessConfig
	if err := json.Unmarshal(host.providers["github"], &worker); err != nil {
		t.Fatal(err)
	}
	var settings struct{ Dir string }
	if err := json.Unmarshal(worker.Config, &settings); err != nil {
		t.Fatal(err)
	}
	workerDir := filepath.Join(spaces, shas[github], "worker")
	if !slices.Equal(worker.Command, []string{filepath.Join(workerDir, "mirum-github-worker"+exe)}) || settings.Dir != workerDir {
		t.Fatalf("worker=%+v dir=%q", worker, settings.Dir)
	}
	for _, path := range append(host.monitor, host.queues["github"][0], worker.Command[0]) {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
	// Space accounts must not see the queue, and the queue keeps no worker.
	if _, err := os.Stat(filepath.Join(spaces, shas[github], "queue")); !os.IsNotExist(err) {
		t.Fatalf("queue unpacked for spaces: %v", err)
	}
	if goruntime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(state, "queue", shas[github]))
		if err != nil || info.Mode().Perm() != 0750 {
			t.Fatalf("queue directory: %v %v", info, err)
		}
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale directory remains: %v", err)
	}
}

func TestComponentsRejected(t *testing.T) {
	cfg := poolConfig(t)
	monitor, github := hostIdentity("monitor", "monitor", "any"), hostIdentity("provider", "github", "gnu")
	if _, err := verifyComponents(cfg, writeComponents(t, "0.0.1", monitor, github)); err == nil || !strings.Contains(err.Error(), "expected "+mirumconfig.Version) {
		t.Fatalf("other version: %v", err)
	}
	if _, err := verifyComponents(cfg, filepath.Join(t.TempDir(), "components.json")); err == nil {
		t.Fatal("a missing components file was accepted with spaces configured")
	}
	if _, err := verifyComponents(&Config{}, filepath.Join(t.TempDir(), "components.json")); err != nil {
		t.Fatalf("an empty configuration needs no components: %v", err)
	}
	for name, identities := range map[string][]component.Identity{
		"no monitor":  {github},
		"no provider": {monitor},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := verifyComponents(cfg, writeComponents(t, mirumconfig.Version, identities...)); err == nil {
				t.Fatal("incomplete components were accepted")
			}
		})
	}
	if goruntime.GOOS == "linux" {
		musl := hostIdentity("provider", "github", "musl")
		if _, err := verifyComponents(cfg, writeComponents(t, mirumconfig.Version, monitor, github, musl)); err == nil || !strings.Contains(err.Error(), "ABI") {
			t.Fatalf("two ABIs: %v", err)
		}
	}
}
