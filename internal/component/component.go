// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

// Package component describes released component archives: their manifests,
// the installer-owned components file, verification and safe extraction.
package component

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// ErrInvalid reports a manifest, record or archive that breaks the model.
var ErrInvalid = errors.New("invalid component")

var namePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// Identity is shared by the build manifest, the components file and the
// manifest inside each archive.
type Identity struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	OS   string `json:"os"`
	Arch string `json:"arch"`
	ABI  string `json:"abi"`
}

// Slug is <kind>-<name>, shortened to <kind> when both are equal.
func (i Identity) Slug() string {
	if i.Name == i.Kind {
		return i.Kind
	}
	return i.Kind + "-" + i.Name
}

func (i Identity) String() string {
	return fmt.Sprintf("%s %s/%s/%s", i.Slug(), i.OS, i.Arch, i.ABI)
}

// Validate checks the platform vocabulary of docs/draft/components.md.
func (i Identity) Validate() error {
	if !slices.Contains([]string{"controller", "monitor", "provider"}, i.Kind) {
		return fmt.Errorf("%w: unknown kind %q", ErrInvalid, i.Kind)
	}
	if !namePattern.MatchString(i.Name) {
		return fmt.Errorf("%w: invalid name %q", ErrInvalid, i.Name)
	}
	if i.Kind != "provider" && i.Name != i.Kind {
		return fmt.Errorf("%w: %s must be named %q", ErrInvalid, i.Kind, i.Kind)
	}
	if !slices.Contains([]string{"linux", "darwin", "windows"}, i.OS) {
		return fmt.Errorf("%w: unknown os %q", ErrInvalid, i.OS)
	}
	if !slices.Contains([]string{"amd64", "arm64"}, i.Arch) {
		return fmt.Errorf("%w: unknown arch %q", ErrInvalid, i.Arch)
	}
	abis := []string{"any"}
	if i.OS == "linux" {
		abis = []string{"gnu", "musl", "any"}
	}
	if !slices.Contains(abis, i.ABI) {
		return fmt.Errorf("%w: abi %q is not valid for %s", ErrInvalid, i.ABI, i.OS)
	}
	return nil
}

// Installable reports whether the components file may list this kind; the
// controller is installed by the installer itself.
func (i Identity) Installable() bool {
	return i.Kind == "monitor" || i.Kind == "provider"
}
