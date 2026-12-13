// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component

import (
	"encoding/json/v2"
	"fmt"
	"path"
	"regexp"
	"strings"

	"dimidiumlabs.io/mirum/internal/config"
)

// Protocol is required in both signed releases and individual archives.
const Protocol = config.Protocol

var (
	sha256Pattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
)

// Part is one directory of an archive and the command that starts it.
type Part struct {
	Command []string `json:"command"`
}

// Manifest is manifest.json at the root of a component archive.
type Manifest struct {
	SchemaVersion int    `json:"schemaVersion"`
	Product       string `json:"product"`
	Protocol      int    `json:"protocol"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	Identity
	Parts map[string]Part `json:"parts"`
}

// ParseManifest decodes and validates an archive manifest.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: manifest: %w", ErrInvalid, err)
	}
	if err := m.validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Manifest) validate() error {
	if m.SchemaVersion != 1 {
		return fmt.Errorf("%w: unsupported archive manifest schema %d", ErrInvalid, m.SchemaVersion)
	}
	if m.Protocol != Protocol {
		return fmt.Errorf("%w: protocol %d, expected %d", ErrInvalid, m.Protocol, Protocol)
	}
	if !namePattern.MatchString(m.Product) {
		return fmt.Errorf("%w: archive manifest product %q", ErrInvalid, m.Product)
	}
	if !versionPattern.MatchString(m.Version) {
		return fmt.Errorf("%w: archive manifest version %q", ErrInvalid, m.Version)
	}
	if err := m.Identity.Validate(); err != nil {
		return err
	}
	for name, part := range m.Parts {
		if !namePattern.MatchString(name) {
			return fmt.Errorf("%w: invalid part name %q", ErrInvalid, name)
		}
		// The command lives inside its own part directory.
		if len(part.Command) == 0 || !localPath(part.Command[0]) || !strings.HasPrefix(part.Command[0], name+"/") {
			return fmt.Errorf("%w: part %q needs a command inside %s/", ErrInvalid, name, name)
		}
	}
	return nil
}

// localPath accepts a clean relative slash-separated path without "..".
func localPath(name string) bool {
	return name != "" && path.Clean(name) == name && !path.IsAbs(name) &&
		name != ".." && !strings.HasPrefix(name, "../") && !strings.Contains(name, "\\")
}

// Artifact is one file of a release, as listed by the build manifest.
type Artifact struct {
	Filename string `json:"filename"`
	SHA256   string `json:"sha256"`
	Size     int64  `json:"size"`
	Kind     string `json:"kind"`
	Name     string `json:"name,omitempty"`
	OS       string `json:"os,omitempty"`
	Arch     string `json:"arch,omitempty"`
	ABI      string `json:"abi,omitempty"`
}

// Identity is meaningful for component artifacts only.
func (a Artifact) Identity() Identity {
	return Identity{Kind: a.Kind, Name: a.Name, OS: a.OS, Arch: a.Arch, ABI: a.ABI}
}

// Release is <product>/builds/<version>/manifest.json.
type Release struct {
	SchemaVersion int        `json:"schemaVersion"`
	Product       string     `json:"product"`
	Protocol      int        `json:"protocol"`
	Version       string     `json:"version"`
	Commit        string     `json:"commit"`
	Artifacts     []Artifact `json:"artifacts"`
}

// ParseRelease decodes and validates a build manifest.
func ParseRelease(data []byte) (*Release, error) {
	var r Release
	if err := json.Unmarshal(data, &r, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("%w: release manifest: %w", ErrInvalid, err)
	}
	if r.SchemaVersion != 2 {
		return nil, fmt.Errorf("%w: unsupported release manifest schema %d", ErrInvalid, r.SchemaVersion)
	}
	if r.Protocol != Protocol {
		return nil, fmt.Errorf("%w: protocol %d, expected %d", ErrInvalid, r.Protocol, Protocol)
	}
	if !namePattern.MatchString(r.Product) || !versionPattern.MatchString(r.Version) || len(r.Artifacts) == 0 {
		return nil, fmt.Errorf("%w: release manifest for %s %s", ErrInvalid, r.Product, r.Version)
	}
	names := make(map[string]bool, len(r.Artifacts))
	for _, a := range r.Artifacts {
		if a.Size <= 0 || !localPath(a.Filename) || strings.Contains(a.Filename, "/") || names[a.Filename] {
			return nil, fmt.Errorf("%w: release artifact %q", ErrInvalid, a.Filename)
		}
		names[a.Filename] = true
		if !sha256Pattern.MatchString(a.SHA256) {
			return nil, fmt.Errorf("%w: release artifact %q checksum", ErrInvalid, a.Filename)
		}
		if a.Kind == "engine" || a.Identity().Installable() {
			if err := a.Identity().Validate(); err != nil {
				return nil, fmt.Errorf("release artifact %q: %w", a.Filename, err)
			}
		}
	}
	return &r, nil
}
