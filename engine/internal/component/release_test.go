// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	. "dimidiumlabs.io/mirum/engine/internal/component"
	ct "dimidiumlabs.io/mirum/engine/internal/component/componenttest"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

func newMirror(t *testing.T) (*ct.Mirror, Artifact) {
	t.Helper()
	m := ct.NewMirror(t, testVersion)
	artifact := m.Add(t, testDriver, driverEntries(t))
	m.Publish(t)
	return m, artifact
}

func TestResolveVersion(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "mirum"), 0755); err != nil {
		t.Fatal(err)
	}
	source, err := NewSource(root, "test")
	if err != nil {
		t.Fatal(err)
	}
	if v, err := ResolveVersion(t.Context(), source, "mirum", "0.1.0"); err != nil || v != "0.1.0" {
		t.Fatalf("pinned version without index: %q, %v", v, err)
	}
	index := `{"schemaVersion":1,"channels":{"stable":"2.0.0"},"protocols":{"1":{"stable":"1.2.0","dev":"1.3.0-dev.1"},"2":{"stable":"2.0.0"}}}`
	if err := os.WriteFile(filepath.Join(root, "mirum", "index.json"), []byte(index), 0644); err != nil {
		t.Fatal(err)
	}
	for selector, want := range map[string]string{"stable": "1.2.0", "dev": "1.3.0-dev.1"} {
		if v, err := ResolveVersion(t.Context(), source, "mirum", selector); err != nil || v != want {
			t.Errorf("%s: %q, %v", selector, v, err)
		}
	}
}

func TestFetchRelease(t *testing.T) {
	m, artifact := newMirror(t)
	source, err := NewSource(m.Root, "test")
	if err != nil {
		t.Fatal(err)
	}
	release, err := FetchRelease(t.Context(), source, m.Product, testVersion, m.Fingerprint, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(release.Artifacts) != 1 || release.Artifacts[0] != artifact {
		t.Fatalf("artifacts=%+v", release.Artifacts)
	}
	path, err := release.Download(t.Context(), source, artifact, filepath.Join(t.TempDir(), "archives"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Check(path, Entry{Identity: artifact.Identity(), SHA256: artifact.SHA256}, release); err != nil {
		t.Fatal(err)
	}

	// The same layout is served over HTTP.
	server := httptest.NewServer(http.FileServer(http.Dir(m.Root)))
	defer server.Close()
	remote, err := NewSource(server.URL+"/", "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FetchRelease(t.Context(), remote, m.Product, testVersion, m.Fingerprint, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchRelease(t.Context(), remote, m.Product, "9.9.9", m.Fingerprint, time.Now()); err == nil {
		t.Fatal("missing release was accepted")
	}
}

func TestFetchReleaseRejectsBrokenChain(t *testing.T) {
	for name, breakMirror := range map[string]func(*testing.T, *ct.Mirror){
		"incompatible signed protocol": func(t *testing.T, m *ct.Mirror) {
			data, err := os.ReadFile(filepath.Join(m.Builds(), "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			m.Sign(t, bytes.Replace(data, []byte(`"protocol":1`), []byte(`"protocol":2`), 1))
		},
		"other key": func(t *testing.T, m *ct.Mirror) {
			other, _ := ct.NewKey(t)
			m.PublishKeys(t, other)
		},
		"revoked key": func(t *testing.T, m *ct.Mirror) {
			if err := m.Key.RevokeKey(packet.KeyCompromised, "test", nil); err != nil {
				t.Fatal(err)
			}
			m.PublishKeys(t, m.Key)
		},
		"signature by another key": func(t *testing.T, m *ct.Mirror) {
			other, _ := ct.NewKey(t)
			m.PublishKeys(t, m.Key, other)
			data, err := os.ReadFile(filepath.Join(m.Builds(), "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			m.Key = other
			m.Sign(t, data)
		},
		"changed signature": func(t *testing.T, m *ct.Mirror) {
			m.Write(t, "manifest.json.asc", []byte("invalid"))
		},
		"changed manifest": func(t *testing.T, m *ct.Mirror) {
			m.Write(t, "manifest.json", []byte(`{"schemaVersion":2}`))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := newMirror(t)
			breakMirror(t, m)
			source, err := NewSource(m.Root, "test")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := FetchRelease(t.Context(), source, m.Product, testVersion, m.Fingerprint, time.Now()); err == nil {
				t.Fatal("broken chain was accepted")
			}
		})
	}
}

func TestDownloadRejectsChangedArchive(t *testing.T) {
	m, artifact := newMirror(t)
	m.Write(t, artifact.Filename, []byte("changed"))
	source, err := NewSource(m.Root, "test")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	release, err := FetchRelease(t.Context(), source, m.Product, testVersion, m.Fingerprint, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Download(t.Context(), source, artifact, dir); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err=%v", err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestNewSource(t *testing.T) {
	for _, mirror := range []string{"", "relative/dir", "ftp://example"} {
		if _, err := NewSource(mirror, "test"); err == nil {
			t.Errorf("mirror %q was accepted", mirror)
		}
	}
	if _, err := NormalizeFingerprint("81A6 F031 32C9 37A3 BDFD AA61 AB7E 0B75 CF1A 3760"); err != nil {
		t.Fatal(err)
	}
}
