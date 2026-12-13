// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/windows/svc"
)

func nextStatus(t *testing.T, changes <-chan svc.Status) svc.Status {
	t.Helper()
	select {
	case status := <-changes:
		return status
	case <-time.After(5 * time.Second):
		t.Fatal("service did not update status")
		return svc.Status{}
	}
}

func TestServiceShutdown(t *testing.T) {
	for _, test := range []struct {
		name    string
		command svc.Cmd
	}{{"stop", svc.Stop}, {"shutdown", svc.Shutdown}, {"pre-shutdown", svc.PreShutdown}} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			requests := make(chan svc.ChangeRequest, 1)
			changes := make(chan svc.Status, 16)
			cleaning := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			h := &handler{ctx: ctx, name: "mirum", logDir: t.TempDir(), run: func(ctx context.Context) error {
				<-ctx.Done()
				close(cleaning)
				<-release
				return nil
			}}
			done := make(chan struct{})
			var code uint32
			go func() {
				_, code = h.Execute(nil, requests, changes)
				close(done)
			}()
			t.Cleanup(func() {
				cancel()
				releaseOnce.Do(func() { close(release) })
				select {
				case <-done:
				case <-time.After(5 * time.Second):
					t.Error("service did not finish cleanup")
				}
			})
			if status := nextStatus(t, changes); status.State != svc.StartPending {
				t.Fatalf("initial status: %+v", status)
			}
			if status := nextStatus(t, changes); status.State != svc.Running ||
				status.Accepts != svc.AcceptStop|svc.AcceptShutdown|svc.AcceptPreShutdown {
				t.Fatalf("running status: %+v", status)
			}
			requests <- svc.ChangeRequest{Cmd: svc.Interrogate}
			if status := nextStatus(t, changes); status.State != svc.Running {
				t.Fatalf("interrogate status: %+v", status)
			}
			requests <- svc.ChangeRequest{Cmd: test.command}
			status := nextStatus(t, changes)
			if status.State != svc.StopPending || status.CheckPoint == 0 || status.Accepts != 0 {
				t.Fatalf("shutdown status: %+v", status)
			}
			select {
			case <-cleaning:
			case <-time.After(5 * time.Second):
				t.Fatal("application context was not cancelled")
			}
			select {
			case <-done:
				t.Fatal("service exited before application cleanup")
			default:
			}
			next := nextStatus(t, changes)
			if next.State != svc.StopPending || next.CheckPoint <= status.CheckPoint {
				t.Fatalf("no shutdown progress: %+v -> %+v", status, next)
			}
			releaseOnce.Do(func() { close(release) })
			select {
			case <-done:
				if code != 0 || h.err != nil {
					t.Fatalf("service exit = %d, %v", code, h.err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("service did not finish")
			}
		})
	}
}

func TestServiceFailure(t *testing.T) {
	want := errors.New("application failed")
	dir := t.TempDir()
	h := &handler{ctx: t.Context(), name: "mirum", logDir: dir, run: func(context.Context) error { return want }}
	specific, code := h.Execute(nil, make(chan svc.ChangeRequest), make(chan svc.Status, 16))
	if !specific || code == 0 || !errors.Is(h.err, want) {
		t.Fatalf("service failure = %v, %d, %v", specific, code, h.err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "mirum.log"))
	if err != nil || len(data) == 0 {
		t.Fatalf("missing failure diagnostic: %q, %v", data, err)
	}
}

func TestStopTimeout(t *testing.T) {
	changes := make(chan svc.Status, 16)
	if err := waitForStop(make(chan error), changes, time.Millisecond); !errors.Is(err, errStopTimeout) {
		t.Fatalf("shutdown timeout = %v", err)
	}
	if status := nextStatus(t, changes); status.State != svc.StopPending {
		t.Fatalf("timeout status = %+v", status)
	}
}

func TestServiceLogFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	h := &handler{ctx: t.Context(), name: "mirum", logDir: path, run: func(context.Context) error {
		t.Fatal("application started without logs")
		return nil
	}}
	specific, code := h.Execute(nil, make(chan svc.ChangeRequest), make(chan svc.Status, 16))
	if !specific || code == 0 || h.err == nil {
		t.Fatalf("startup failure = %v, %d, %v", specific, code, h.err)
	}
}
