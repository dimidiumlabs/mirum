// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

//go:build !windows

package slot

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"golang.org/x/sys/unix"
)

// Pin a directory without following the final link or opening a replacement
// regular file. Chmod by descriptor cannot affect a swapped-in symlink target.
func cleanupChmod(parent *os.Root, name string, expected fs.FileInfo) (err error) {
	if !expected.IsDir() {
		return fmt.Errorf("refusing to chmod cleanup file %q", name)
	}
	directory, err := parent.Open(".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	fd, err := unix.Openat(int(directory.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "open cleanup directory", Path: name, Err: err}
	}
	file := os.NewFile(uintptr(fd), name)
	defer func() { err = errors.Join(err, file.Close()) }()
	actual, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(expected, actual) {
		return fmt.Errorf("cleanup directory changed: %q", name)
	}
	return file.Chmod(expected.Mode().Perm() | 0o700)
}
