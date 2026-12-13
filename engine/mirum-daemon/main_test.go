// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"encoding/json/v2"
	"flag"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"dimidiumlabs.io/mirum/internal/runtime"
)

// Run the real entry point in a subprocess so exit codes and the absence of
// service/process startup are covered, not just the config loader.
func TestCheckConfigProcess(t *testing.T) {
	if os.Getenv("MIRUM_TEST_CHECK_CONFIG") != "1" {
		return
	}
	os.Args = append([]string{"mirum-daemon"}, flag.Args()...)
	main()
	os.Exit(0)
}

func TestCheckConfig(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	damaged := `{"components":[{"kind":"monitor","name":"monitor","os":"linux","arch":"amd64","abi":"any","sha256":"` +
		strings.Repeat("0", 64) + `","archive":"missing.tar.gz"}]}`
	for _, tt := range []struct {
		name, ext, data, format, components, want string
	}{
		{"json", ".json", `{"instanceId":"host"}`, "", "", ""},
		{"temporary json", "", `{"instanceId":"host"}`, "json", "", ""},
		{"missing account", ".json", strings.Replace(poolConfigJSON, `"user":"builder"`, `"user":"mirum_missing_7f4e3d"`, 1), "", "", "mirum_missing_7f4e3d"},
		{"invalid reference", ".json", strings.Replace(poolConfigJSON, `"slot":"workers"`, `"slot":"missing"`, 1), "", "", "unknown slot pool"},
		{"removed runtime directory", ".json", `{"instanceId":"host","directories":{"runtime":"./runner"}}`, "", "", "runtime"},
		{"broken components", ".json", `{"instanceId":"host"}`, "", damaged, "Invalid components"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "candidate"+tt.ext)
			if err := os.WriteFile(path, []byte(tt.data), 0600); err != nil {
				t.Fatal(err)
			}
			if tt.components != "" {
				if err := os.WriteFile(filepath.Join(dir, "components.json"), []byte(tt.components), 0600); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"-test.run=^TestCheckConfigProcess$", "--", "-config-check", "-config", path}
			if tt.format != "" {
				args = append(args, "-config-format", tt.format)
			}
			cmd := exec.Command(self, args...)
			cmd.Env = append(os.Environ(), "MIRUM_TEST_CHECK_CONFIG=1")
			cmd.Dir = dir
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.Output()
			output := append(stdout, stderr.Bytes()...)
			if tt.name == "missing account" {
				var diagnostic struct {
					Kind    string `json:"kind"`
					Message string `json:"message"`
				}
				if err := json.Unmarshal(stdout, &diagnostic); err != nil {
					t.Fatalf("identity diagnostic: %v; stdout=%s", err, stdout)
				}
				if diagnostic.Kind != "space_identity" || !strings.Contains(diagnostic.Message, "mirum_missing_7f4e3d") {
					t.Fatalf("identity diagnostic: %+v", diagnostic)
				}
			} else if len(stdout) != 0 {
				t.Fatalf("unexpected config-check stdout: %s", stdout)
			}
			if tt.want == "" {
				if err != nil || len(output) != 0 {
					t.Fatalf("config-check: %v, output=%s", err, output)
				}
			} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || !strings.Contains(string(output), tt.want) {
				t.Fatalf("config-check: %v, output=%s, want exit 1 and %q", err, output, tt.want)
			}
			if _, err := os.Stat(filepath.Join(dir, "mirum")); !os.IsNotExist(err) {
				t.Fatalf("config-check created daemon state: %v", err)
			}
		})
	}
}

func TestSpaceUsesConfiguredAccount(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	if account.Uid == "0" || (goruntime.GOOS == "windows" && !strings.HasPrefix(account.Uid, "S-1-5-21-")) {
		t.Skip("requires a regular non-root current account")
	}
	target, err := runtime.LookupUser(account.Username)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "mirum-monitor"
	if goruntime.GOOS == "windows" {
		name += ".exe"
	}
	// NewSpace only resolves the executable; it does not start it or create HOME.
	monitor := filepath.Join(bin, name)
	if err := os.WriteFile(monitor, nil, 0755); err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := json.Unmarshal([]byte(poolConfigJSON), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Spaces[0].Base().User = account.Username
	pool := &runtime.Pool{}
	defer pool.Close()
	s, err := cfg.Spaces[0].NewSpace(cfg.Slots[0], 1, []string{monitor}, nil, pool)
	if err != nil {
		t.Fatal(err)
	}
	if s.Cwd() != target.HomeDir {
		t.Fatalf("space cwd=%q, configured account home=%q", s.Cwd(), target.HomeDir)
	}
}

func TestSpaceRejectsMissingAccount(t *testing.T) {
	var cfg Config
	if err := json.Unmarshal([]byte(poolConfigJSON), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Spaces[0].Base().User = "mirum_missing_7f4e3d"
	pool := &runtime.Pool{}
	defer pool.Close()
	s, err := cfg.Spaces[0].NewSpace(cfg.Slots[0], 1, []string{"/monitor"}, nil, pool)
	if err == nil || s != nil || !strings.Contains(err.Error(), `space "build"`) || !strings.Contains(err.Error(), cfg.Spaces[0].Base().User) {
		t.Fatalf("missing space account: space=%v error=%v", s, err)
	}
}
