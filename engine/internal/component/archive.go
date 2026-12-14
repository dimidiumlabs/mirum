// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// maxManifest bounds manifest.json inside an archive.
const maxManifest = 1 << 20

// archiveReader hashes every byte of an archive while its tar stream is read.
type archiveReader struct {
	file *os.File
	hash hash.Hash
	gzip *gzip.Reader
	tar  *tar.Reader
}

func openArchive(name string) (*archiveReader, error) {
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	r := &archiveReader{file: file, hash: sha256.New()}
	r.gzip, err = gzip.NewReader(io.TeeReader(file, r.hash))
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("%w: %s: %w", ErrInvalid, name, err)
	}
	r.tar = tar.NewReader(r.gzip)
	return r, nil
}

// nextEntry returns the following entry with its slash-separated relative name.
func nextEntry(r *tar.Reader) (*tar.Header, string, error) {
	header, err := r.Next()
	if err != nil {
		return nil, "", err
	}
	name := strings.TrimSuffix(strings.TrimPrefix(header.Name, "./"), "/")
	if name == "" || name == "." {
		return header, ".", nil
	}
	if !localPath(name) {
		return nil, "", fmt.Errorf("%w: unsafe archive path %q", ErrInvalid, header.Name)
	}
	return header, name, nil
}

// finish drains the archive and compares its checksum.
func (r *archiveReader) finish(sha string) error {
	if _, err := io.Copy(io.Discard, r.gzip); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if _, err := io.Copy(io.Discard, r.file); err != nil {
		return err
	}
	if got := hex.EncodeToString(r.hash.Sum(nil)); got != sha {
		return fmt.Errorf("%w: archive sha256 %s, expected %s", ErrInvalid, got, sha)
	}
	return nil
}

func (r *archiveReader) Close() error { return r.file.Close() }

// Inspect verifies the archive checksum and returns its manifest.
func Inspect(name, sha string) (*Manifest, error) {
	return readArchive(name, sha, "", nil)
}

// readArchive inspects all parts or unpacks only the requested ones.
// The manifest and part archives may occur in any order.
func readArchive(name, sha, dest string, parts []string) (*Manifest, error) {
	r, err := openArchive(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var manifest *Manifest
	seen := make(map[string]bool)
	for {
		header, entry, err := nextEntry(r.tar)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if part, ok := strings.CutSuffix(entry, ".tar"); ok {
			if header.Typeflag != tar.TypeReg || !namePattern.MatchString(part) || seen[part] {
				return nil, fmt.Errorf("%w: %s: invalid or duplicate part %q", ErrInvalid, name, entry)
			}
			seen[part] = true
			if dest == "" || slices.Contains(parts, part) {
				if err := readPart(r.tar, dest, part); err != nil {
					return nil, fmt.Errorf("%s: %s: %w", name, entry, err)
				}
			}
			continue
		}
		if entry != "manifest.json" || header.Typeflag != tar.TypeReg {
			continue
		}
		if manifest != nil {
			return nil, fmt.Errorf("%w: %s has several manifests", ErrInvalid, name)
		}
		data, err := io.ReadAll(io.LimitReader(r.tar, maxManifest+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxManifest {
			return nil, fmt.Errorf("%w: %s manifest is too large", ErrInvalid, name)
		}
		if manifest, err = ParseManifest(data); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if err := r.finish(sha); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if manifest == nil {
		return nil, fmt.Errorf("%w: %s has no manifest.json", ErrInvalid, name)
	}
	for part := range manifest.Parts {
		if !seen[part] {
			return nil, fmt.Errorf("%w: %s has no %s.tar", ErrInvalid, name, part)
		}
	}
	if len(seen) != len(manifest.Parts) {
		return nil, fmt.Errorf("%w: %s contains undeclared parts", ErrInvalid, name)
	}
	for _, part := range parts {
		if !seen[part] {
			return nil, fmt.Errorf("%w: %s has no %s.tar", ErrInvalid, name, part)
		}
	}
	return manifest, nil
}

// readPart streams a single uncompressed tar, confining links to that part.
func readPart(src io.Reader, dest, part string) error {
	var root *os.Root
	if dest != "" {
		dir := filepath.Join(dest, part)
		if err := os.Mkdir(dir, 0755); err != nil {
			return err
		}
		var err error
		root, err = os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
	}
	r := tar.NewReader(src)
	empty := true
	for {
		header, entry, err := nextEntry(r)
		if err == io.EOF {
			if empty {
				return fmt.Errorf("%w: empty part", ErrInvalid)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		if entry == "." {
			continue
		}
		empty = false
		if root != nil {
			if err := extractEntry(root, r, header, entry); err != nil {
				return fmt.Errorf("%s: %w", entry, err)
			}
		}
	}
}

// Check verifies a recorded archive. During installation, also match it
// against the signed release from which it was selected.
func Check(name string, entry Entry, release *Release) (*Manifest, error) {
	manifest, err := Inspect(name, entry.SHA256)
	if err != nil {
		return nil, err
	}
	if manifest.Identity != entry.Identity {
		return nil, fmt.Errorf("%w: %s contains %s, recorded as %s", ErrInvalid, name, manifest.Identity, entry.Identity)
	}
	if release != nil && (manifest.Product != release.Product || manifest.Version != release.Version || manifest.Commit != release.Commit) {
		return nil, fmt.Errorf("%w: %s contains %s %s (%s), expected %s %s (%s)", ErrInvalid, name,
			manifest.Product, manifest.Version, manifest.Commit, release.Product, release.Version, release.Commit)
	}
	return manifest, nil
}

// Extract unpacks the named parts of an archive into root/<sha256> and returns
// that directory. The archive is verified while it is read, and the directory
// appears only complete: an existing one is reused. The directory gets perm
// and, unless gid is negative, that group.
func Extract(name, sha, root string, parts []string, perm os.FileMode, gid int) (_ string, err error) {
	dest := filepath.Join(root, sha)
	if info, err := os.Lstat(dest); err == nil && info.IsDir() {
		return dest, nil
	}
	if err := os.MkdirAll(root, 0755); err != nil {
		return "", err
	}
	if err := os.Chmod(root, 0755); err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(root, "."+sha+"-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(temp))
		}
	}()
	if _, err := readArchive(name, sha, temp, parts); err != nil {
		return "", err
	}
	// Directories must stay traversable whatever the process umask is.
	if err := filepath.WalkDir(temp, func(path string, d os.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return os.Chmod(path, 0755)
	}); err != nil {
		return "", err
	}
	if gid >= 0 {
		if err := os.Chown(temp, 0, gid); err != nil {
			return "", err
		}
	}
	if err := os.Chmod(temp, perm); err != nil {
		return "", err
	}
	if err := os.Rename(temp, dest); err != nil {
		// Another extraction of the same archive completed first.
		if info, statErr := os.Lstat(dest); statErr == nil && info.IsDir() {
			return dest, os.RemoveAll(temp)
		}
		return "", err
	}
	return dest, nil
}

// extractEntry writes one entry through root, which refuses to leave the
// extraction directory. Only directories, regular files and relative
// symbolic links inside the directory are accepted; special bits are dropped.
func extractEntry(root *os.Root, r io.Reader, header *tar.Header, name string) error {
	local := filepath.FromSlash(name)
	if err := realParents(root, local); err != nil {
		return err
	}
	if dir := filepath.Dir(local); dir != "." {
		if err := root.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	switch header.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(local, 0755)
	case tar.TypeReg:
		mode := os.FileMode(0644)
		if header.Mode&0111 != 0 {
			mode = 0755
		}
		file, err := root.OpenFile(local, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if err != nil {
			return err
		}
		if _, err := io.Copy(file, r); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		// The process umask must not narrow the archive's modes.
		return root.Chmod(local, mode)
	case tar.TypeSymlink:
		link := header.Linkname
		if strings.Contains(link, "\\") || path.IsAbs(link) || !localPath(path.Join(path.Dir(name), link)) {
			return fmt.Errorf("%w: symbolic link to %q leaves the archive", ErrInvalid, link)
		}
		return root.Symlink(filepath.FromSlash(link), local)
	default:
		return fmt.Errorf("%w: unsupported entry type %q", ErrInvalid, header.Typeflag)
	}
}

// realParents refuses to write through a symbolic link from the archive, so
// that every entry lands where its name says.
func realParents(root *os.Root, local string) error {
	parent := ""
	for _, element := range strings.Split(filepath.Dir(local), string(filepath.Separator)) {
		if element == "." {
			break
		}
		parent = filepath.Join(parent, element)
		info, err := root.Lstat(parent)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: %s is not a directory", ErrInvalid, filepath.ToSlash(parent))
		}
	}
	return nil
}

// Prune removes everything in root except the directories named in keep,
// including interrupted extractions.
func Prune(root string, keep map[string]bool) error {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if !keep[entry.Name()] {
			errs = append(errs, os.RemoveAll(filepath.Join(root, entry.Name())))
		}
	}
	return errors.Join(errs...)
}
