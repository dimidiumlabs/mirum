// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package service

import (
	"context"
	"errors"
	"testing"
)

func TestConsoleReturn(t *testing.T) {
	type key struct{}
	parent := context.WithValue(t.Context(), key{}, "inherited")
	want := errors.New("application failed")
	got := runConsole(parent, func(ctx context.Context) error {
		if ctx.Value(key{}) != "inherited" {
			t.Fatal("parent context was replaced")
		}
		if ctx.Err() != nil {
			t.Fatal("context already cancelled")
		}
		return want
	})
	if !errors.Is(got, want) {
		t.Fatalf("runConsole = %v", got)
	}
}
