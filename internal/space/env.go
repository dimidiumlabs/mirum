// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package space

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/slot"
)

// EnvSpace owns the space layout and storage lifetimes. Its root is mirum-monitor's cwd.
type EnvSpace struct {
	root, spaceType, slotType string

	mu sync.Mutex // serialises NewSlot's use of FileLastSlot
}

func NewEnvSpace(root, spaceType, slotType string) *EnvSpace {
	return &EnvSpace{root: root, spaceType: spaceType, slotType: slotType}
}

// Directories on the way to a slot's files have one-letter names: on Windows,
// tools without long-path support fail once a path or working directory
// passes the legacy limit, and these prefixes are part of every such path.
// Logs are off those paths and keep readable names.
func (f *EnvSpace) DirRoot() string     { return f.root }
func (f *EnvSpace) DirTemp() string     { return filepath.Join(f.root, "t") }
func (f *EnvSpace) DirCache() string    { return filepath.Join(f.root, "c") }
func (f *EnvSpace) DirSlots() string    { return filepath.Join(f.root, "s") }
func (f *EnvSpace) DirLogJobs() string  { return filepath.Join(f.root, "l", "jobs") }
func (f *EnvSpace) DirLogSlots() string { return filepath.Join(f.root, "l", "slots") }
func (f *EnvSpace) DirLogSpace() string { return filepath.Join(f.root, "l", "space") }

func (f *EnvSpace) ClearTmp() error {
	return slot.Cleanup(f.DirTemp())
}

func (f *EnvSpace) ClearCache() error {
	return slot.Cleanup(f.DirCache())
}

func (f *EnvSpace) ClearSlots() error {
	return slot.Cleanup(f.DirSlots())
}

func (f *EnvSpace) Clear(cache bool) error {
	err := errors.Join(f.ClearTmp(), f.ClearSlots())
	if cache {
		err = errors.Join(err, f.ClearCache())
	}
	return err
}

func (f *EnvSpace) Prepare() error {
	if err := f.Clear(false); err != nil {
		slog.Warn("Space cleanup incomplete", "path", f.root, "err", err)
	}

	dirs := []string{f.DirTemp(), f.DirCache(), f.DirSlots(), f.DirLogJobs(), f.DirLogSlots(), f.DirLogSpace()}
	for _, name := range dirs {
		if err := os.MkdirAll(name, 0o700); err != nil {
			return fmt.Errorf("prepare space: %w", err)
		}
	}

	return nil
}

func (f *EnvSpace) Environ() map[string]string {
	return map[string]string{
		"MIRUM_VERSION":    config.Version,
		"MIRUM_SPACE_TYPE": f.spaceType,

		"MIRUM_SPACE_DIR_LOG":   f.DirLogSpace(),
		"MIRUM_SPACE_DIR_TMP":   f.DirTemp(),
		"MIRUM_SPACE_DIR_CACHE": f.DirCache(),
	}
}

// FileLastSlot records the name of the last slot created, so names never
// repeat while the space lives, even after slot logs are removed.
func (f *EnvSpace) FileLastSlot() string { return filepath.Join(f.root, ".mirum-last-slot") }

// NewSlot creates the next slot's directory and its log directory. Names
// count up in Crockford base32, so they stay short and sort in creation order.
// The next name follows FileLastSlot and every slot name in either directory,
// so a lost or stale record cannot hand out a name still in use. The record is
// written before the directories: a crash in between skips that name rather
// than reusing it. Both directories are created exclusively, so a name taken
// by another process is skipped rather than shared.
func (f *EnvSpace) NewSlot() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, dir := range []string{f.DirSlots(), f.DirLogSlots()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", fmt.Errorf("create slot: %w", err)
		}
	}
	next, err := f.nextSlotNumber()
	if err != nil {
		return "", fmt.Errorf("create slot: %w", err)
	}
	for range slotNameAttempts {
		if next >= slotNameLimit {
			return "", fmt.Errorf("create slot: all %d slot names are used", slotNameLimit)
		}
		name := slotName(next)
		next++
		if err := writeFileAtomic(f.FileLastSlot(), []byte(name+"\n")); err != nil {
			return "", fmt.Errorf("create slot: record %s: %w", name, err)
		}
		logs := filepath.Join(f.DirLogSlots(), name)
		if err := os.Mkdir(logs, 0o700); err != nil {
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return "", fmt.Errorf("create slot: %w", err)
		}
		if err := os.Mkdir(filepath.Join(f.DirSlots(), name), 0o700); err != nil {
			if errors.Is(err, fs.ErrExist) {
				if err := os.Remove(logs); err != nil {
					return "", fmt.Errorf("create slot: %w", err)
				}
				continue
			}
			return "", fmt.Errorf("create slot: %w", errors.Join(err, os.Remove(logs)))
		}
		return name, nil
	}
	return "", fmt.Errorf("create slot: no free name after %d attempts", slotNameAttempts)
}

// nextSlotNumber returns one past the highest of FileLastSlot and the slot
// names in the slot and slot log directories. A missing or unreadable record
// counts as none; entries that are not slot names are ignored.
func (f *EnvSpace) nextSlotNumber() (uint32, error) {
	var next uint32
	switch data, err := os.ReadFile(f.FileLastSlot()); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return 0, err
	default:
		if n, ok := parseSlotName(strings.TrimSpace(string(data))); ok {
			next = n + 1
		} else {
			slog.Warn("Ignoring unreadable slot record", "path", f.FileLastSlot())
		}
	}
	for _, dir := range []string{f.DirSlots(), f.DirLogSlots()} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return 0, err
		}
		for _, entry := range entries {
			if n, ok := parseSlotName(entry.Name()); ok && n >= next {
				next = n + 1
			}
		}
	}
	return next, nil
}

func (f *EnvSpace) CleanSlot(name string) error {
	home := filepath.Join(f.DirSlots(), name)
	logs := filepath.Join(f.DirLogSlots(), name)

	return errors.Join(slot.Cleanup(home), slot.Cleanup(logs))
}

// Slot names are slotNameWidth Crockford base32 digits in lower case: no
// i, l, o or u, so a name read off a screen is not misread, and digits sort
// before letters, so names sort in creation order. Case-insensitive file
// systems and Bazel's lower-cased Windows paths rule out mixed case.
const (
	slotNameAlphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	slotNameWidth    = 4
	slotNameLimit    = 1 << (5 * slotNameWidth)
	// Names taken outside NewSlot are skipped one by one; the bound only
	// stops a broken file system from looping forever.
	slotNameAttempts = 64
)

// writeFileAtomic replaces path with data through a temporary file and a
// rename, so a reader never sees a partial record.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

func slotName(n uint32) string {
	var name [slotNameWidth]byte
	for i := len(name) - 1; i >= 0; i-- {
		name[i] = slotNameAlphabet[n%32]
		n /= 32
	}
	return string(name[:])
}

func parseSlotName(name string) (uint32, bool) {
	if len(name) != slotNameWidth {
		return 0, false
	}
	var n uint32
	for _, c := range strings.ToLower(name) {
		digit := strings.IndexRune(slotNameAlphabet, c)
		if digit < 0 {
			return 0, false
		}
		n = n*32 + uint32(digit)
	}
	return n, true
}
