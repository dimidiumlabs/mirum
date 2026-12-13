// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

func TestFetchRelease(t *testing.T) {
	m, artifact := newMirror(t)
	source, err := NewSource(m.Root, "test")
	if err != nil {
		t.Fatal(err)
	}
	release, err := FetchRelease(t.Context(), source, testVersion, m.Fingerprint, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(release.Artifacts) != 2 || release.Artifacts[1] != artifact {
		t.Fatalf("artifacts=%+v", release.Artifacts)
	}
	path, err := Download(t.Context(), source, testVersion, artifact, filepath.Join(t.TempDir(), "archives"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Check(path, Entry{Identity: artifact.Identity(), SHA256: artifact.SHA256}, testVersion); err != nil {
		t.Fatal(err)
	}

	// The same layout is served over HTTP.
	server := httptest.NewServer(http.FileServer(http.Dir(m.Root)))
	defer server.Close()
	remote, err := NewSource(server.URL+"/", "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := FetchRelease(t.Context(), remote, testVersion, m.Fingerprint, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := FetchRelease(t.Context(), remote, "9.9.9", m.Fingerprint, time.Now()); err == nil {
		t.Fatal("missing release was accepted")
	}
}

func TestFetchReleaseRejectsBrokenChain(t *testing.T) {
	for name, breakMirror := range map[string]func(*testing.T, *ct.Mirror){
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
			sums, err := os.ReadFile(filepath.Join(m.Builds(), "SHASUMS256"))
			if err != nil {
				t.Fatal(err)
			}
			m.Key = other
			m.Sign(t, string(sums))
		},
		"changed checksums": func(t *testing.T, m *ct.Mirror) {
			m.Write(t, "SHASUMS256", []byte(strings.Repeat("0", 64)+"  manifest.json\n"))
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
			if _, err := FetchRelease(t.Context(), source, testVersion, m.Fingerprint, time.Now()); err == nil {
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
	if _, err := Download(t.Context(), source, testVersion, artifact, dir); !errors.Is(err, ErrInvalid) {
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
