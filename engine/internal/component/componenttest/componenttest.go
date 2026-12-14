// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

// Package componenttest builds component archives and signed mirrors for tests.
package componenttest

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"dimidiumlabs.io/mirum/engine/internal/component"
	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// Entry is one tar member.
type Entry struct {
	Header tar.Header
	Body   string
}

func File(name, body string, mode int64) Entry {
	return Entry{tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: mode, Size: int64(len(body))}, body}
}

func Dir(name string) Entry {
	return Entry{Header: tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0755}}
}

func Symlink(name, target string) Entry {
	return Entry{Header: tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}}
}

// Manifest renders manifest.json; parts map a part to its command.
func Manifest(t testing.TB, identity component.Identity, version string, parts map[string][]string) string {
	t.Helper()
	document := map[string]any{
		"schemaVersion": 1, "product": "mirum", "protocol": component.Protocol, "version": version, "commit": "0123",
		"kind": identity.Kind, "name": identity.Name, "os": identity.OS, "arch": identity.Arch, "abi": identity.ABI,
	}
	commands := make(map[string]component.Part, len(parts))
	for part, command := range parts {
		commands[part] = component.Part{Command: command}
	}
	document["parts"] = commands
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// Entries places each program at the root of its part's tar archive.
func Entries(t testing.TB, identity component.Identity, version string, programs map[string]string) []Entry {
	t.Helper()
	suffix := ""
	if identity.OS == "windows" {
		suffix = ".exe"
	}
	parts := make(map[string][]string, len(programs))
	names := make([]string, 0, len(programs))
	for part, program := range programs {
		parts[part] = []string{program + suffix}
		names = append(names, part)
	}
	sort.Strings(names)
	entries := []Entry{Dir("./"), File("./manifest.json", Manifest(t, identity, version, parts), 0644)}
	for _, part := range names {
		entries = append(entries, Part(t, part, File("./"+parts[part][0], "#!/bin/sh\n", 0755)))
	}
	return entries
}

// Part builds an uncompressed <name>.tar member.
func Part(t testing.TB, name string, entries ...Entry) Entry {
	t.Helper()
	var buffer bytes.Buffer
	writeTar(t, &buffer, entries)
	return File("./"+name+".tar", buffer.String(), 0644)
}

func writeTar(t testing.TB, w io.Writer, entries []Entry) {
	t.Helper()
	archive := tar.NewWriter(w)
	for _, entry := range entries {
		header := entry.Header
		if err := archive.WriteHeader(&header); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(entry.Body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
}

// WriteArchive writes a tar.gz and returns its path and sha256.
func WriteArchive(t testing.TB, dir, name string, entries []Entry) (string, string) {
	t.Helper()
	var buffer bytes.Buffer
	compressed := gzip.NewWriter(&buffer)
	writeTar(t, compressed, entries)
	if err := compressed.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, buffer.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return path, digest(buffer.Bytes())
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Filename is the release name of a component archive.
func Filename(identity component.Identity, version string) string {
	prefix := "mirum"
	if identity.Kind != "engine" {
		prefix += "-" + identity.Name
	}
	return fmt.Sprintf("%s-%s-%s-%s-%s.tar.gz", prefix, identity.OS, identity.Arch, identity.ABI, version)
}

// Mirror lays out packages.gpg and one signed release like the real mirror.
type Mirror struct {
	Product     string
	Root        string
	Version     string
	Key         *openpgp.Entity
	Fingerprint string
	Artifacts   []component.Artifact
}

func NewMirror(t testing.TB, version string) *Mirror {
	t.Helper()
	m := &Mirror{Product: "mirum", Root: t.TempDir(), Version: version}
	m.Key, m.Fingerprint = NewKey(t)
	m.PublishKeys(t, m.Key)
	return m
}

// NewKey generates a signing key and returns its primary fingerprint.
func NewKey(t testing.TB) (*openpgp.Entity, string) {
	t.Helper()
	key, err := openpgp.NewEntity("mirum test", "", "test@invalid", nil)
	if err != nil {
		t.Fatal(err)
	}
	return key, strings.ToUpper(hex.EncodeToString(key.PrimaryKey.Fingerprint))
}

// PublishKeys replaces packages.gpg.
func (m *Mirror) PublishKeys(t testing.TB, keys ...*openpgp.Entity) {
	t.Helper()
	var buffer bytes.Buffer
	w, err := armor.Encode(&buffer, openpgp.PublicKeyType, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if err := key.Serialize(w); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Root, "packages.gpg"), buffer.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
}

// Builds is the directory of the mirrored release.
func (m *Mirror) Builds() string {
	return filepath.Join(m.Root, m.Product, "builds", m.Version)
}

// Add places an archive in the release; Publish lists it.
func (m *Mirror) Add(t testing.TB, identity component.Identity, entries []Entry) component.Artifact {
	t.Helper()
	name := Filename(identity, m.Version)
	path, sha := WriteArchive(t, m.Builds(), name, entries)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	artifact := component.Artifact{Filename: name, SHA256: sha, Size: info.Size(),
		Kind: identity.Kind, Name: identity.Name, OS: identity.OS, Arch: identity.Arch, ABI: identity.ABI}
	m.Artifacts = append(m.Artifacts, artifact)
	return artifact
}

// Publish creates and signs a release manifest.
func (m *Mirror) Publish(t testing.TB) {
	t.Helper()
	index := fmt.Sprintf(`{"schemaVersion":1,"protocols":{"%d":{"stable":%q,"dev":%q}}}`, component.Protocol, m.Version, m.Version)
	if err := os.WriteFile(filepath.Join(m.Root, m.Product, "index.json"), []byte(index), 0644); err != nil {
		t.Fatal(err)
	}
	release, err := json.Marshal(component.Release{SchemaVersion: 2, Product: m.Product, Protocol: component.Protocol, Version: m.Version, Commit: "0123", Artifacts: m.Artifacts})
	if err != nil {
		t.Fatal(err)
	}
	m.Sign(t, release)
}

// Write replaces a file of the release.
func (m *Mirror) Write(t testing.TB, name string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(m.Builds(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Builds(), name), data, 0644); err != nil {
		t.Fatal(err)
	}
}

// Sign writes the manifest and a detached signature made with Key.
func (m *Mirror) Sign(t testing.TB, data []byte) {
	t.Helper()
	m.Write(t, "manifest.json", data)
	var signature bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&signature, m.Key, bytes.NewReader(data), nil); err != nil {
		t.Fatal(err)
	}
	m.Write(t, "manifest.json.asc", signature.Bytes())
}
