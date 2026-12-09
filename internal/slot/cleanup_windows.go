// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package slot

import (
	"io/fs"
	"os"
)

// Root.Chmod on Windows opens the final entry with OPEN_REPARSE_POINT:
// a replacement symlink is not followed.
func cleanupChmod(parent *os.Root, name string, expected fs.FileInfo) error {
	mode := expected.Mode().Perm() | 0o600
	if expected.IsDir() {
		mode |= 0o100
	}
	return parent.Chmod(name, mode)
}
