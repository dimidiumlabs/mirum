// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

const (
	logSize    = 10 * 1024 * 1024
	logBackups = 5
)

// rotatingLog is serialized by slog.TextHandler. Children write to pipes,
// never to the rotating file, so Windows can rename it without open handles.
type rotatingLog struct {
	path    string
	file    *os.File
	size    int64
	limit   int64
	backups int
}

func openLog(path string, limit int64, backups int) (*rotatingLog, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	return &rotatingLog{path: path, file: file, size: info.Size(), limit: limit, backups: backups}, nil
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	// Keep each slog record intact, even if one record exceeds the limit.
	if l.size > 0 && l.size+int64(len(p)) > l.limit {
		if err := l.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := l.file.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *rotatingLog) rotate() error {
	if err := l.file.Close(); err != nil {
		return err
	}
	for i := l.backups; i > 0; i-- {
		dest := fmt.Sprintf("%s.%d", l.path, i)
		if err := os.Remove(dest); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		source := l.path
		if i > 1 {
			source = fmt.Sprintf("%s.%d", l.path, i-1)
		}
		if err := os.Rename(source, dest); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	l.file, l.size = file, 0
	return nil
}

func (l *rotatingLog) Close() error { return l.file.Close() }

// redirectLogs installs the service's slog handler. The daemon logs directly;
// unstructured output from children is converted into records, not fed back
// through the default logger's stderr. Call cleanup only after reaping children.
func redirectLogs(ctx context.Context, name, dir string) (func() error, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	file, err := openLog(filepath.Join(dir, name+".log"), logSize, logBackups)
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(file, nil))
	out, closeOut, err := captureStream(context.WithoutCancel(ctx), logger, "stdout", slog.LevelInfo)
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	stderr, closeErr, err := captureStream(context.WithoutCancel(ctx), logger, "stderr", slog.LevelInfo)
	if err != nil {
		return nil, errors.Join(err, closeOut(), file.Close())
	}
	restoreHandles, err := redirectHandles(out, stderr)
	if err != nil {
		return nil, errors.Join(err, closeOut(), closeErr(), file.Close())
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	oldLogger, oldLog, oldFlags := slog.Default(), log.Writer(), log.Flags()
	os.Stdout, os.Stderr = out, stderr
	slog.SetDefault(logger)
	return func() error {
		// Drain stream records while the service handler is still open.
		os.Stdout, os.Stderr = oldOut, oldErr
		err := errors.Join(restoreHandles(), closeOut(), closeErr())
		slog.SetDefault(oldLogger)
		log.SetOutput(oldLog)
		log.SetFlags(oldFlags)
		return errors.Join(err, file.Close())
	}, nil
}

func captureStream(ctx context.Context, logger *slog.Logger, stream string, level slog.Level) (*os.File, func() error, error) {
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- errors.Join(logStream(ctx, logger, stream, level, reader), reader.Close())
	}()
	return writer, func() error {
		err := writer.Close()
		return errors.Join(err, <-done)
	}, nil
}

func logStream(ctx context.Context, logger *slog.Logger, stream string, level slog.Level, reader io.Reader) error {
	// Bound memory for children that write arbitrarily long lines, without
	// dropping their output. Such lines become multiple records.
	lines := bufio.NewReaderSize(reader, 64*1024)
	for {
		line, err := lines.ReadSlice('\n')
		if len(line) > 0 {
			message := strings.TrimSuffix(strings.TrimSuffix(string(line), "\n"), "\r")
			logger.Log(ctx, level, message, "stream", stream)
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}
