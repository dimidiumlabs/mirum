// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

//go:build !windows

package runtime

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestSpaceHome(t *testing.T) {
	for _, tt := range []struct {
		name       string
		mode       os.FileMode
		wrongOwner bool
		want       string
	}{
		{"private", 0700, false, ""},
		{"readable", 0755, false, ""},
		{"group writable", 0770, false, "writable by group or others"},
		{"other writable", 0702, false, "writable by group or others"},
		{"wrong owner", 0700, true, "must be owned"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Chmod(home, tt.mode); err != nil {
				t.Fatal(err)
			}
			u := &User{Name: "builder", HomeDir: home, uid: uint32(os.Getuid())}
			if tt.wrongOwner {
				u.uid++
			}
			err := validateSpaceHome(u)
			if tt.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("home check: %v, want %q", err, tt.want)
			}
		})
	}
	u := &User{Name: "builder", HomeDir: filepath.Join(t.TempDir(), "missing")}
	if err := validateSpaceHome(u); err == nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing home: %v", err)
	}
	if err := os.WriteFile(u.HomeDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateSpaceHome(u); err == nil || !strings.Contains(err.Error(), "must be a directory") {
		t.Fatalf("non-directory home: %v", err)
	}
}

func TestSpaceRejectsReservedIdentity(t *testing.T) {
	for _, u := range []*User{
		{Name: "root-alias", uid: 0},
		{Name: "mirum", uid: 123},
	} {
		if err := u.ValidateSpace(); err == nil {
			t.Fatalf("accepted reserved identity %q", u.Name)
		}
	}
}

func TestUserLaunch(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to test switching to another account")
	}
	user, err := LookupUser("nobody")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp("/tmp", "mirum-user-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(home, int(user.uid), int(user.gid)); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "daemon-secret")
	if err := os.WriteFile(secret, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	pool := &Pool{}
	defer pool.Close()
	var stderr bytes.Buffer
	// The shell and its id subprocesses must have the target identity. Report
	// through the inherited control channel, not stdout; create state as that user.
	child, err := pool.Start(t.Context(), ChildSpec{Command: Command{
		Path: "/bin/sh", Args: []string{"-c", `exec 1>&"$3"
id -u
id -g
id -G
pwd
printf '%s\n' "$HOME" "$USER" "$LOGNAME"
test ! -r "$1" || exit 90
mkdir work && echo owned > work/file`, "identity", secret},
		Dir: home, User: user, Env: user.Environ(), Stderr: &stderr,
	}})
	if err != nil {
		t.Fatal(err)
	}
	report, err := io.ReadAll(child.Connection())
	if err != nil {
		t.Fatal(err)
	}
	if code, err := child.Wait(); err != nil || code != 0 {
		t.Fatalf("child: code=%d error=%v stderr=%s", code, err, &stderr)
	}
	lines := strings.Split(strings.TrimSpace(string(report)), "\n")
	if len(lines) != 7 || lines[0] != strconv.FormatUint(uint64(user.uid), 10) || lines[1] != strconv.FormatUint(uint64(user.gid), 10) || lines[3] != home || lines[4] != user.HomeDir || lines[5] != user.Name || lines[6] != user.Name {
		t.Fatalf("identity report: %q", report)
	}
	groups := strings.Fields(lines[2])
	want := make([]string, len(user.groups))
	for i, group := range user.groups {
		want[i] = strconv.FormatUint(uint64(group), 10)
	}
	slices.Sort(groups)
	slices.Sort(want)
	if !slices.Equal(groups, slices.Compact(want)) {
		t.Fatalf("groups: %v, want %v", groups, want)
	}
	info, err := os.Stat(filepath.Join(home, "work", "file"))
	if err != nil {
		t.Fatal(err)
	}
	if stat := info.Sys().(*syscall.Stat_t); stat.Uid != user.uid || stat.Gid != user.gid {
		t.Fatalf("child state ownership: uid=%d gid=%d", stat.Uid, stat.Gid)
	}
}
