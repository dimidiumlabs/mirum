// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package slot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Cleanup removes disposable storage, retrying permission failures. It returns
// errors to its caller, which decides whether cleanup failure is fatal.
func Cleanup(path string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("cleanup %q: %w", path, err)
		}
	}()
	if path == "" {
		return nil
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	volume := filepath.VolumeName(absolute)
	base := volume + string(os.PathSeparator)
	name, err := filepath.Rel(base, absolute)
	if err != nil {
		return err
	}
	if name == "." {
		return fmt.Errorf("refusing to clean filesystem root %q", path)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	parent, name, err := cleanupParent(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	first := parent.RemoveAll(name)
	if first == nil || !errors.Is(first, fs.ErrPermission) {
		return first
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errors.Join(first, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return first
	}
	if !info.IsDir() {
		// Unix unlink needs a writable directory, not a writable file. Avoid
		// chmod of files that could be hardlinked into an external cache.
		if runtime.GOOS != "windows" || !info.Mode().IsRegular() {
			return first
		}
		repair := cleanupChmod(parent, name, info)
		return errors.Join(repair, parent.RemoveAll(name))
	}

	// Open and identify the directory before changing it. Inaccessible
	// directories are left alone rather than repaired through an unsafe path.
	directory, err := parent.OpenRoot(name)
	if err != nil {
		return errors.Join(first, err)
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	actual, err := directory.Stat(".")
	if err != nil {
		return err
	}
	if !os.SameFile(info, actual) {
		return fmt.Errorf("cleanup directory changed: %q", path)
	}

	var failures []error
	walkErr := fs.WalkDir(directory.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			failures = append(failures, walkErr)
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || (!entry.IsDir() && runtime.GOOS != "windows") {
			return nil
		}
		info, err := entry.Info()
		if err == nil {
			mode := info.Mode().Perm() | 0o600
			if entry.IsDir() {
				mode |= 0o100
			}
			if mode != info.Mode().Perm() {
				var parent *os.Root
				var leaf string
				parent, leaf, err = cleanupParent(directory, filepath.FromSlash(name))
				if err == nil {
					err = errors.Join(cleanupChmod(parent, leaf, info), parent.Close())
				}
			}
		}
		if err != nil {
			failures = append(failures, err)
			if entry.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	return errors.Join(append(failures, walkErr, parent.RemoveAll(name))...)
}

// cleanupParent pins each ancestor and rejects symbolic links, including links
// in the input path before the cleanup target. Root containment alone would not
// stop an intermediate link from redirecting cleanup to a sibling tree.
func cleanupParent(root *os.Root, path string) (*os.Root, string, error) {
	if !filepath.IsLocal(path) {
		return nil, "", fmt.Errorf("cleanup path is not local: %q", path)
	}
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, "", err
	}
	parts := strings.Split(filepath.Clean(path), string(os.PathSeparator))
	for _, name := range parts[:len(parts)-1] {
		info, err := current.Lstat(name)
		if err != nil {
			return nil, "", errors.Join(err, current.Close())
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, "", errors.Join(fmt.Errorf("cleanup ancestor is not a real directory: %q", name), current.Close())
		}
		next, err := current.OpenRoot(name)
		if err != nil {
			return nil, "", errors.Join(err, current.Close())
		}
		actual, statErr := next.Stat(".")
		if statErr != nil || !os.SameFile(info, actual) {
			return nil, "", errors.Join(fmt.Errorf("cleanup ancestor changed: %q", name), statErr, next.Close(), current.Close())
		}
		if err := current.Close(); err != nil {
			return nil, "", errors.Join(err, next.Close())
		}
		current = next
	}
	return current, parts[len(parts)-1], nil
}
