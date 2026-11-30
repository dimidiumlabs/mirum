// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

//go:build !windows

package service

import (
	"context"
	"os"
)

func redirectHandles(_, _ *os.File) (func() error, error) {
	return func() error { return nil }, nil
}

func runService(ctx context.Context, _, _ string, run func(context.Context) error) error {
	return runConsole(ctx, run)
}
