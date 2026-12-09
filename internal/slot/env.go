// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package slot

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

type EnvSlot struct {
	name, rootDir, logsDir, slotType string
}

func NewEnvSlot(name, rootDir, logsDir, slotType string) *EnvSlot {
	return &EnvSlot{name: name, rootDir: rootDir, logsDir: logsDir, slotType: slotType}
}

func (f *EnvSlot) Name() string { return f.name }

// One-letter names keep the slot's paths short on Windows; see space.EnvSpace.
func (f *EnvSlot) DirWork() string  { return filepath.Join(f.rootDir, "w") }
func (f *EnvSlot) DirTemp() string  { return filepath.Join(f.rootDir, "t") }
func (f *EnvSlot) DirCache() string { return filepath.Join(f.rootDir, "c") }

func (f *EnvSlot) ClearTmp() error {
	return Cleanup(f.DirTemp())
}

func (f *EnvSlot) ClearCache() error {
	return Cleanup(f.DirCache())
}

func (f *EnvSlot) Clear(cache bool) error {
	err := f.ClearTmp()
	if cache {
		err = errors.Join(err, f.ClearCache())
	}
	return err
}

func (f *EnvSlot) Environ() map[string]string {
	return map[string]string{
		"MIRUM_SLOT_TYPE": f.slotType,

		"MIRUM_SLOT_DIR_LOG":   f.logsDir,
		"MIRUM_SLOT_DIR_TMP":   f.DirTemp(),
		"MIRUM_SLOT_DIR_CACHE": f.DirCache(),
	}
}

// Prepare resets job-scoped storage without touching the reusable workspace.
func (f *EnvSlot) Prepare() error {
	if err := f.Clear(false); err != nil {
		slog.Warn("Slot cleanup incomplete", "path", f.rootDir, "err", err)
	}
	dirs := []string{f.DirWork(), f.DirTemp(), f.DirCache()}
	for _, name := range dirs {
		if err := os.MkdirAll(name, 0o700); err != nil {
			return fmt.Errorf("prepare slot: %w", err)
		}
	}

	return nil
}
