// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"dimidiumlabs.io/mirum/internal/config"
)

func TestCommand(t *testing.T) {
	for _, tt := range []struct {
		name  string
		args  []string
		want  string
		err   bool
		exact bool
	}{
		{
			name:  "version",
			exact: true,
			args:  []string{"version"},
			want: fmt.Sprintf("Build label: %s\nBuild target: %s/%s\nBuild SCM revision: %s\nGo version: %s\n",
				config.Version, runtime.GOOS, runtime.GOARCH, config.Commit, runtime.Version()),
		},
		{name: "GNU version", args: []string{"version", "--gnu"}, want: "mirum " + config.Version + "\n", exact: true},
		{name: "version flag", args: []string{"--version"}, want: "mirum " + config.Version + "\n", exact: true},
		{name: "help", args: []string{"--help"}, want: "version"},
		{name: "no arguments", want: "Usage:"},
		{name: "version help", args: []string{"version", "--help"}, want: "Show build information"},
		{name: "unknown command", args: []string{"unknown"}, err: true},
		{name: "unknown flag", args: []string{"version", "--unknown"}, err: true},
		{name: "extra argument", args: []string{"version", "extra"}, err: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cmd := newCommand()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(append([]string{}, tt.args...))
			err := cmd.Execute()
			if (err != nil) != tt.err {
				t.Fatalf("Execute() error = %v, want error %v", err, tt.err)
			}
			if tt.exact {
				if out.String() != tt.want {
					t.Fatalf("output = %q, want %q", out.String(), tt.want)
				}
			} else if !strings.Contains(out.String(), tt.want) {
				t.Fatalf("output = %q, want substring %q", out.String(), tt.want)
			}
		})
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.ErrUnsupported }

func TestVersionWriteError(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"version", "--gnu"}, {"--version"}} {
		cmd := newCommand()
		cmd.SetArgs(args)
		cmd.SetOut(failingWriter{})
		if err := cmd.Execute(); !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("Execute(%v) error = %v, want %v", args, err, errors.ErrUnsupported)
		}
	}
}
