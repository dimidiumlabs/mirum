// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

const stopTimeout = 60 * time.Second

var errStopTimeout = errors.New("service shutdown exceeded 60 seconds")

func runService(ctx context.Context, name, logDir string, run func(context.Context) error) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return fmt.Errorf("detect Windows service: %w", err)
	}
	if !isService {
		return runConsole(ctx, run)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	h := &handler{ctx: ctx, name: name, logDir: logDir, run: run, done: make(chan struct{})}
	if err := svc.Run(name, h); err != nil {
		return fmt.Errorf("run Windows service: %w", err)
	}
	select {
	case <-h.done:
		return h.err
	default:
		return errors.New("Windows service dispatcher stopped before application cleanup")
	}
}

type handler struct {
	ctx    context.Context
	name   string
	logDir string
	run    func(context.Context) error
	err    error
	done   chan struct{}
}

func (h *handler) Execute(_ []string, requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	h.err = h.execute(requests, changes)
	if h.done != nil {
		close(h.done)
	}
	if h.err != nil {
		return true, 1
	}
	return false, 0
}

func (h *handler) execute(requests <-chan svc.ChangeRequest, changes chan<- svc.Status) (err error) {
	changes <- svc.Status{State: svc.StartPending, WaitHint: 10000}
	closeLogs, err := redirectLogs(h.ctx, h.name, h.logDir)
	if err != nil {
		return fmt.Errorf("open service logs: %w", err)
	}
	defer func() {
		if err != nil {
			slog.ErrorContext(context.WithoutCancel(h.ctx), "Service stopped", "err", err)
		}
		// A timed-out application may still own pipe handles. Do not wait for
		// them here: the caller must exit the process on this fatal error.
		if !errors.Is(err, errStopTimeout) {
			err = errors.Join(err, closeLogs())
		}
	}()

	ctx, cancel := context.WithCancel(h.ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()

	status := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown | svc.AcceptPreShutdown}
	changes <- status
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return waitForStop(done, changes, stopTimeout)
		case request, ok := <-requests:
			if !ok || request.Cmd == svc.Stop || request.Cmd == svc.Shutdown || request.Cmd == svc.PreShutdown {
				cancel()
				return waitForStop(done, changes, stopTimeout)
			}
			if request.Cmd == svc.Interrogate {
				changes <- status
			}
		}
	}
}

// Update OS handles too: Go runtime panic output and native libraries bypass
// os.Stdout/os.Stderr and use GetStdHandle directly.
func redirectHandles(stdout, stderr *os.File) (func() error, error) {
	oldOut, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil {
		return nil, err
	}
	oldErr, err := windows.GetStdHandle(windows.STD_ERROR_HANDLE)
	if err != nil {
		return nil, err
	}
	if err := windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, windows.Handle(stdout.Fd())); err != nil {
		return nil, err
	}
	if err := windows.SetStdHandle(windows.STD_ERROR_HANDLE, windows.Handle(stderr.Fd())); err != nil {
		return nil, errors.Join(err, windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, oldOut))
	}
	return func() error {
		return errors.Join(
			windows.SetStdHandle(windows.STD_OUTPUT_HANDLE, oldOut),
			windows.SetStdHandle(windows.STD_ERROR_HANDLE, oldErr),
		)
	}, nil
}

func waitForStop(done <-chan error, changes chan<- svc.Status, limit time.Duration) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	status := svc.Status{State: svc.StopPending, WaitHint: 10000, CheckPoint: 1}
	changes <- status
	for {
		select {
		case err := <-done:
			return err
		case <-ticker.C:
			status.CheckPoint++
			changes <- status
		case <-timeout.C:
			return errStopTimeout
		}
	}
}
