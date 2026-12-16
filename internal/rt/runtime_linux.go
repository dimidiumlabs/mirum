// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

//go:build linux

package rt

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
)

// Pipe returns a pipe whose ends close on exec unless explicitly passed to a child.
func Pipe() (*os.File, *os.File, error) { return os.Pipe() }

// ProcessIDs returns a snapshot of process IDs visible to this process,
// including its own ID. A process may exit before it is inspected.
func ProcessIDs() ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var pids []int
	for _, entry := range entries {
		if pid, err := strconv.Atoi(entry.Name()); err == nil && entry.IsDir() {
			pids = append(pids, pid)
		}
	}
	return pids, nil
}

// LookupProcessEnv reads an environment variable from /proc/<pid>/environ.
// This normally reflects the environment at exec, not subsequent setenv calls.
// The boolean distinguishes a missing variable from an empty value. Reading
// another process's environment may fail due to permissions or process exit.
func LookupProcessEnv(pid int, name string) (string, bool, error) {
	if err := validateProcessEnvArgs(pid, name); err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "environ"))
	if err != nil {
		return "", false, err
	}
	value, found := lookupEnvBlock(data, name)
	return value, found, nil
}

// testReadProcessEnv exercises the Windows memory reader only.
func testReadProcessEnv(env, name string) (string, bool, error) {
	return "", false, errors.ErrUnsupported
}
