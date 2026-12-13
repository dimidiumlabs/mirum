// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

// Package service owns the process lifecycle under a service manager or console.
package service

import (
	"context"
	"os/signal"

	"dimidiumlabs.io/mirum/internal/runtime"
)

// Run starts the application and waits for its shutdown, including cleanup.
// On Windows it connects to SCM when launched as a service and captures output
// in logDir. Console and Unix launches retain their existing standard streams.
// The application must return after ctx is cancelled.
func Run(ctx context.Context, name, logDir string, run func(context.Context) error) error {
	return runService(ctx, name, logDir, run)
}

func runConsole(parent context.Context, run func(context.Context) error) error {
	ctx, stop := signal.NotifyContext(parent, runtime.TerminationSignals()...)
	defer stop()
	return run(ctx)
}
