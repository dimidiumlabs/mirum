// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"bytes"
	"errors"
	"fmt"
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

func TestFetchReleaseChannels(t *testing.T) {
	m, _ := newMirror(t)
	source, err := NewSource(m.Root, "test")
	if err != nil {
		t.Fatal(err)
	}
	fetch := func(selector string) (*Release, error) {
		return FetchRelease(t.Context(), source, m.Product, selector, m.Fingerprint, time.Now())
	}
	index := filepath.Join(m.Root, m.Product, "index.json")
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	if _, err := fetch(testVersion); err != nil {
		t.Fatalf("exact version without index: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(m.Builds(), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	sign := func(version string, protocol int) {
		t.Helper()
		m.Version = version
		manifest := bytes.ReplaceAll(data, []byte(testVersion), []byte(version))
		manifest = bytes.Replace(manifest, []byte(fmt.Sprintf(`"protocol":%d`, Protocol)), []byte(fmt.Sprintf(`"protocol":%d`, protocol)), 1)
		m.Sign(t, manifest)
	}
	sign("2.0.0", Protocol+1)
	sign("2.0.0-dev.3+abc", Protocol+1)
	sign("1.11.0", Protocol+1)
	sign("1.10.0", Protocol)
	sign("1.4.0-dev.10+abc", Protocol)
	// The index is unordered. Newer unpromoted builds, the RC and the other
	// build at the dev head's precedence have no files and must be skipped.
	const contents = `{"schemaVersion":1,"channels":{"stable":"2.0.0","dev":"2.0.0-dev.3+abc"},
		"versions":["1.2.3","1.4.0-dev.9","1.10.0","2.0.0-dev.3+abc","1.11.0","2.0.0",
		"3.0.0","3.0.0-dev.1","1.5.0-rc.1","2.0.0-dev.3+xyz","1.4.0-dev.10+abc"]}`
	if err := os.WriteFile(index, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
	for selector, want := range map[string]string{"stable": "1.10.0", "dev": "1.4.0-dev.10+abc"} {
		release, err := fetch(selector)
		if err != nil || release.Version != want {
			t.Fatalf("%s: %+v, %v", selector, release, err)
		}
	}
	if _, err := fetch("2.0.0"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incompatible pin: %v", err)
	}
	sign("1.10.0", Protocol+1)
	sign(testVersion, Protocol+1)
	if _, err := fetch("stable"); err == nil || !strings.Contains(err.Error(), "no stable release") {
		t.Fatalf("no compatible stable release: %v", err)
	}
}

func TestChannelStopsOnBrokenManifest(t *testing.T) {
	m, _ := newMirror(t)
	source, err := NewSource(m.Root, "test")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(m.Builds(), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m.Version = "2.0.0"
	index := `{"schemaVersion":1,"channels":{"stable":"2.0.0"},"versions":["2.0.0","1.2.3"],"protocols":{"1":{"stable":"1.2.3"}}}`
	if err := os.WriteFile(filepath.Join(m.Root, m.Product, "index.json"), []byte(index), 0644); err != nil {
		t.Fatal(err)
	}
	check := func(want error) {
		t.Helper()
		_, err := FetchRelease(t.Context(), source, m.Product, "stable", m.Fingerprint, time.Now())
		if !errors.Is(err, want) {
			t.Fatalf("expected %v, got %v", want, err)
		}
	}
	check(os.ErrNotExist)
	wrongVersion := bytes.Replace(data, []byte(`"protocol":1`), []byte(`"protocol":2`), 1)
	m.Sign(t, wrongVersion)
	check(ErrInvalid)
	head := bytes.ReplaceAll(wrongVersion, []byte(testVersion), []byte(m.Version))
	m.Sign(t, bytes.Replace(head, []byte(`"protocol":2`), []byte(`"protocol":0`), 1))
	check(ErrInvalid)
	m.Sign(t, bytes.Replace(head, []byte(`"sha256":"`), []byte(`"sha256":"bad`), 1))
	check(ErrInvalid)
	m.Sign(t, head)
	m.Write(t, "manifest.json.asc", []byte("invalid"))
	check(ErrInvalid)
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
