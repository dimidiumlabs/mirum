// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.log")
	// Existing output counts towards the first rotation, including on restart.
	if err := os.WriteFile(path, []byte("old!"), 0600); err != nil {
		t.Fatal(err)
	}
	log, err := openLog(path, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range []string{"aaaa", "bbbb", "cccc", "dd"} {
		if n, err := log.Write([]byte(record)); err != nil || n != len(record) {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	for suffix, want := range map[string]string{"": "dd", ".1": "cccc", ".2": "bbbb"} {
		got, err := os.ReadFile(path + suffix)
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", suffix, got, err, want)
		}
	}
	if _, err := os.Stat(path + ".3"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unexpected extra backup: %v", err)
	}
}

func TestRedirectLogs(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr := os.Stdout, os.Stderr
	closeLogs, err := redirectLogs(t.Context(), "mirum", dir)
	if err != nil {
		t.Fatal(err)
	}
	_, outErr := os.Stdout.WriteString("child stdout\n")
	_, errErr := os.Stderr.WriteString("child stderr\n")
	slog.ErrorContext(t.Context(), "daemon diagnostic")
	closeErr := closeLogs()
	if err := errors.Join(outErr, errErr, closeErr); err != nil {
		t.Fatal(err)
	}
	if os.Stdout != stdout || os.Stderr != stderr {
		t.Fatal("standard streams were not restored")
	}
	data, err := os.ReadFile(filepath.Join(dir, "mirum.log"))
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"child stdout", "child stderr", "daemon diagnostic", "stream=stdout", "stream=stderr"} {
		if !strings.Contains(string(data), text) {
			t.Errorf("log missing %q: %s", text, data)
		}
	}
}

func TestLogStream(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	input := strings.Repeat("x", 70*1024) + "\r\nlast"
	if err := logStream(t.Context(), logger, "stdout", slog.LevelInfo, strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	if strings.Count(output.String(), "stream=stdout") != 3 {
		t.Fatalf("long line was lost or truncated: %d bytes of logs", output.Len())
	}
	if !strings.Contains(output.String(), "msg=last") {
		t.Fatal("unterminated final line was lost")
	}
}

func TestLogRecordIsNotSplit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "output.log")
	log, err := openLog(path, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	if _, err := log.Write([]byte("oversized record")); err != nil {
		t.Fatal(err)
	}
	if _, err := log.Write([]byte("next")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path + ".1")
	if err != nil || string(data) != "oversized record" {
		t.Fatalf("split record: %q, %v", data, err)
	}
}

func TestRedirectLogsFailure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "mirum.log"), 0700); err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	if _, err := redirectLogs(t.Context(), "mirum", dir); err == nil {
		t.Fatal("expected open failure")
	}
	if os.Stdout != stdout || os.Stderr != stderr {
		t.Fatal("failed setup changed standard streams")
	}
}
