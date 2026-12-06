// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strings"

	"dimidiumlabs.io/mirum/internal/config"
)

// Settings is the optional components section of the daemon configuration.
// Omitted values come from the build: see config.Mirror and config.SigningKey.
type Settings struct {
	File       string `json:"file,omitempty"`
	Mirror     string `json:"mirror,omitempty"`
	SigningKey string `json:"signingKey,omitempty"`
}

// Resolve fills omitted values. The components file defaults to
// components.json beside the daemon configuration.
func (s Settings) Resolve(daemonConfig string) Settings {
	if s.File == "" {
		s.File = filepath.Join(filepath.Dir(daemonConfig), "components.json")
	}
	if s.Mirror == "" {
		s.Mirror = config.Mirror
	}
	if s.SigningKey == "" {
		s.SigningKey = config.SigningKey
	}
	return s
}

// Entry is one record of the components file.
type Entry struct {
	Identity
	SHA256  string `json:"sha256"`
	Archive string `json:"archive"`
}

// File is the machine-written components file. It is always JSON and is
// rewritten as a whole.
type File struct {
	Components []Entry `json:"components"`
	path       string
}

// Load reads the components file. A missing file is an empty list only when
// allowMissing is set: the installer creates it, the daemon requires it.
func Load(path string, allowMissing bool) (*File, error) {
	f := &File{path: path}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) && allowMissing {
		return f, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read components file: %w", err)
	}
	if err := json.Unmarshal(data, f, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("parse components file %q: %w", path, err)
	}
	seen := make(map[Identity]bool, len(f.Components))
	for _, entry := range f.Components {
		if err := entry.Validate(); err != nil {
			return nil, fmt.Errorf("components file %q: %w", path, err)
		}
		if !entry.Installable() {
			return nil, fmt.Errorf("%w: components file %q lists %s", ErrInvalid, path, entry.Identity)
		}
		if !sha256Pattern.MatchString(entry.SHA256) || entry.Archive == "" {
			return nil, fmt.Errorf("%w: components file %q: %s needs sha256 and archive", ErrInvalid, path, entry.Identity)
		}
		if seen[entry.Identity] {
			return nil, fmt.Errorf("%w: components file %q lists %s twice", ErrInvalid, path, entry.Identity)
		}
		seen[entry.Identity] = true
	}
	return f, nil
}

// ArchivePath resolves a relative archive against the components file directory.
func (f *File) ArchivePath(entry Entry) string {
	if filepath.IsAbs(entry.Archive) {
		return entry.Archive
	}
	return filepath.Join(filepath.Dir(f.path), filepath.FromSlash(entry.Archive))
}

// Put replaces the record with the same identity or adds a new one.
func (f *File) Put(entry Entry) {
	for i := range f.Components {
		if f.Components[i].Identity == entry.Identity {
			f.Components[i] = entry
			return
		}
	}
	f.Components = append(f.Components, entry)
}

// Save writes the file atomically, sorted by identity.
func (f *File) Save() error {
	slices.SortFunc(f.Components, func(a, b Entry) int {
		return strings.Compare(a.String(), b.String())
	})
	if f.Components == nil {
		f.Components = []Entry{}
	}
	data, err := json.Marshal(f, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return writeAtomic(f.path, append(data, '\n'), 0644)
}

// writeAtomic replaces path so that readers see the old or the new content.
func writeAtomic(path string, data []byte, perm os.FileMode) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(temp.Name())
		}
	}()
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(temp.Name(), perm); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

// ConfigDir holds daemon.json and components.json.
func ConfigDir() string {
	switch goruntime.GOOS {
	case "darwin":
		return "/usr/local/etc/mirum"
	case "windows":
		return filepath.Join(programData(), "mirum")
	default:
		return "/etc/mirum"
	}
}

// StateDir holds archives/ and the directories unpacked from them.
func StateDir() string {
	switch goruntime.GOOS {
	case "darwin":
		return "/usr/local/var/mirum"
	case "windows":
		return filepath.Join(programData(), "mirum", "state")
	default:
		return "/var/lib/mirum"
	}
}

func programData() string {
	if dir := os.Getenv("ProgramData"); dir != "" {
		return dir
	}
	return `C:\ProgramData`
}
