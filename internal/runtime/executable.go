// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// ExecutablePath resolves an explicit executable path to an absolute one.
// Components start from the directories they were unpacked to, so a bare name
// is refused rather than searched beside the daemon or in PATH.
func ExecutablePath(name string) (string, error) {
	if filepath.Base(name) == name && filepath.VolumeName(name) == "" {
		return "", fmt.Errorf("%w: executable %q needs an explicit path", os.ErrInvalid, name)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}
