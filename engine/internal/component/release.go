// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"golang.org/x/mod/semver"
)

// maxSigned bounds the key, signature and build manifest.
const maxSigned = 4 << 20

// Source reads files laid out like the mirror: packages.gpg at the root and
// <product>/builds/<version>/ for each release.
type Source interface {
	Open(ctx context.Context, name string) (io.ReadCloser, error)
}

// NewSource accepts an http(s) URL or a local directory.
func NewSource(mirror, userAgent string) (Source, error) {
	if mirror == "" {
		return nil, errors.New("no component mirror is configured")
	}
	if u, err := url.Parse(mirror); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		return &httpSource{base: strings.TrimRight(mirror, "/"), userAgent: userAgent,
			client: &http.Client{Timeout: 30 * time.Minute}}, nil
	}
	if !filepath.IsAbs(mirror) {
		return nil, fmt.Errorf("component mirror %q must be an http(s) URL or an absolute directory", mirror)
	}
	return dirSource(mirror), nil
}

type httpSource struct {
	base, userAgent string
	client          *http.Client
}

func (s *httpSource) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", s.userAgent)
	response, err := s.client.Do(request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", request.URL, response.Status)
	}
	return response.Body, nil
}

type dirSource string

func (s dirSource) Open(_ context.Context, name string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(string(s), filepath.FromSlash(name)))
}

func readSmall(ctx context.Context, source Source, name string) ([]byte, error) {
	r, err := source.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, maxSigned+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > maxSigned {
		return nil, fmt.Errorf("%s is too large", name)
	}
	return data, nil
}

// NormalizeFingerprint accepts the hexadecimal fingerprint with spaces.
func NormalizeFingerprint(fingerprint string) (string, error) {
	value := strings.ToUpper(strings.ReplaceAll(fingerprint, " ", ""))
	if _, err := hex.DecodeString(value); err != nil || (len(value) != 40 && len(value) != 64) {
		return "", fmt.Errorf("invalid signing key fingerprint %q", fingerprint)
	}
	return value, nil
}

// signingKey selects the published key with the expected primary fingerprint.
func signingKey(data []byte, fingerprint string, now time.Time) (*openpgp.Entity, error) {
	keys, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(data))
	if err != nil {
		if keys, err = openpgp.ReadKeyRing(bytes.NewReader(data)); err != nil {
			return nil, fmt.Errorf("read packages.gpg: %w", err)
		}
	}
	var found *openpgp.Entity
	for _, key := range keys {
		if strings.ToUpper(hex.EncodeToString(key.PrimaryKey.Fingerprint)) == fingerprint {
			found = key
		}
	}
	if found == nil {
		return nil, fmt.Errorf("packages.gpg has no key %s", fingerprint)
	}
	if found.Revoked(now) {
		return nil, fmt.Errorf("signing key %s is revoked", fingerprint)
	}
	return found, nil
}

// The mirror requires all three version numbers. Go's semver also accepts v1 and v1.2.
func validVersion(version string) bool {
	return versionPattern.MatchString(version) && semver.IsValid("v"+version)
}

// releaseVersions starts at the promoted channel head. The index can also
// contain newer builds that have not been promoted.
func releaseVersions(ctx context.Context, source Source, product, selector string) ([]string, error) {
	if !namePattern.MatchString(product) {
		return nil, fmt.Errorf("invalid product %q", product)
	}
	if validVersion(selector) {
		return []string{selector}, nil
	}
	if selector != "stable" && selector != "dev" {
		return nil, fmt.Errorf("invalid version %q", selector)
	}
	data, err := readSmall(ctx, source, product+"/index.json")
	if err != nil {
		return nil, err
	}
	var index struct {
		SchemaVersion int               `json:"schemaVersion"`
		Channels      map[string]string `json:"channels"`
		Versions      []string          `json:"versions"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("%s index: %w", product, err)
	}
	head := index.Channels[selector]
	if index.SchemaVersion != 1 || !validVersion(head) || !slices.Contains(index.Versions, head) {
		return nil, fmt.Errorf("%s index has no valid %s channel", product, selector)
	}
	if selector == "stable" && semver.Prerelease("v"+head) != "" {
		return nil, fmt.Errorf("%w: stable channel points to %s", ErrInvalid, head)
	}
	versions := []string{head}
	for _, version := range index.Versions {
		if !validVersion(version) {
			return nil, fmt.Errorf("%w: release version %q", ErrInvalid, version)
		}
		if semver.Compare("v"+version, "v"+head) >= 0 {
			continue
		}
		pre := semver.Prerelease("v" + version)
		if (selector == "stable" && pre == "") || (selector == "dev" && strings.HasPrefix(pre, "-dev.")) {
			versions = append(versions, version)
		}
	}
	slices.SortFunc(versions[1:], func(a, b string) int {
		if order := semver.Compare("v"+b, "v"+a); order != 0 {
			return order
		}
		// Match the publisher's deterministic tie-break for equal precedence.
		return strings.Compare(b, a)
	})
	return slices.Compact(versions), nil
}

// FetchRelease verifies an exact release or finds the first compatible signed
// manifest in a channel. Only a verified protocol mismatch permits fallback.
func FetchRelease(ctx context.Context, source Source, product, selector, fingerprint string, now time.Time) (*Release, error) {
	versions, err := releaseVersions(ctx, source, product, selector)
	if err != nil {
		return nil, err
	}
	fingerprint, err = NormalizeFingerprint(fingerprint)
	if err != nil {
		return nil, err
	}
	keyData, err := readSmall(ctx, source, "packages.gpg")
	if err != nil {
		return nil, err
	}
	key, err := signingKey(keyData, fingerprint, now)
	if err != nil {
		return nil, err
	}
	for _, version := range versions {
		release, err := fetchManifest(ctx, source, product, version, key, now)
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", product, version, err)
		}
		if release.Protocol == Protocol {
			return release, nil
		}
		if selector == version {
			return nil, fmt.Errorf("%w: protocol %d, expected %d", ErrInvalid, release.Protocol, Protocol)
		}
	}
	return nil, fmt.Errorf("%s has no %s release for protocol %d", product, selector, Protocol)
}

func fetchManifest(ctx context.Context, source Source, product, version string, key *openpgp.Entity, now time.Time) (*Release, error) {
	prefix := product + "/builds/" + version + "/"
	data, err := readSmall(ctx, source, prefix+"manifest.json")
	if err != nil {
		return nil, err
	}
	signature, err := readSmall(ctx, source, prefix+"manifest.json.asc")
	if err != nil {
		return nil, err
	}
	config := &packet.Config{Time: func() time.Time { return now }}
	if _, err := openpgp.CheckArmoredDetachedSignature(openpgp.EntityList{key}, bytes.NewReader(data), bytes.NewReader(signature), config); err != nil {
		return nil, fmt.Errorf("%w: manifest.json signature: %w", ErrInvalid, err)
	}
	release, err := parseRelease(data)
	if err != nil {
		return nil, err
	}
	if release.Product != product {
		return nil, fmt.Errorf("%w: manifest of %s describes %s", ErrInvalid, product, release.Product)
	}
	if release.Version != version {
		return nil, fmt.Errorf("%w: manifest of %s describes %s", ErrInvalid, version, release.Version)
	}
	return release, nil
}

// Download copies a release artifact into dir under its filename, verifying
// size and checksum before the file appears.
func (r *Release) Download(ctx context.Context, source Source, artifact Artifact, dir string) (_ string, err error) {
	stream, err := source.Open(ctx, path.Join(r.Product, "builds", r.Version, artifact.Filename))
	if err != nil {
		return "", err
	}
	defer stream.Close()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(dir, "."+artifact.Filename+"-")
	if err != nil {
		return "", err
	}
	defer func() {
		temp.Close()
		if err != nil {
			os.Remove(temp.Name())
		}
	}()
	digest := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, digest), io.LimitReader(stream, artifact.Size+1))
	if err != nil {
		return "", fmt.Errorf("download %s: %w", artifact.Filename, err)
	}
	if size != artifact.Size || hex.EncodeToString(digest.Sum(nil)) != artifact.SHA256 {
		return "", fmt.Errorf("%w: %s does not match the release manifest", ErrInvalid, artifact.Filename)
	}
	if err := temp.Sync(); err != nil {
		return "", err
	}
	if err := temp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(temp.Name(), 0644); err != nil {
		return "", err
	}
	name := filepath.Join(dir, artifact.Filename)
	return name, os.Rename(temp.Name(), name)
}
