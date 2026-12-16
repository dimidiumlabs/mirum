// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package ral_test

import (
	"errors"
	"fmt"
	"math"
	"testing"

	"dimidiumlabs.io/mirum/internal/ral"
)

func TestCPUCapacity(t *testing.T) {
	capacity, err := ral.CPUCapacity()
	if err != nil {
		t.Fatal(err)
	}
	if math.IsNaN(capacity) || math.IsInf(capacity, 0) || capacity <= 0 {
		t.Fatalf("CPU capacity = %g; want a positive finite number", capacity)
	}
	t.Logf("CPU capacity = %g", capacity)
}

func TestMemoryCapacity(t *testing.T) {
	capacity, err := ral.MemoryCapacity()
	if err != nil {
		t.Fatal(err)
	}
	if capacity == 0 {
		t.Fatal("memory capacity is zero")
	}
	t.Logf("memory capacity = %d bytes", capacity)
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		code int
		err  ral.Error
		text string
	}{
		{1, ral.ErrGeneric, "ral: operation failed"},
		{2, ral.ErrInvalid, "ral: invalid argument or resource limit"},
		{3, ral.ErrNoMemory, "ral: out of memory"},
		{4, ral.ErrNotSupported, "ral: operation not supported"},
		{5, ral.ErrOverflow, "ral: result overflow"},
		{6, ral.ErrIO, "ral: I/O error"},
		{7, ral.ErrPermission, "ral: permission denied"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			if int(tc.err) != tc.code {
				t.Errorf("status = %d; want %d", tc.err, tc.code)
			}
			if got := tc.err.Error(); got != tc.text {
				t.Errorf("message = %q; want %q", got, tc.text)
			}
			wrapped := fmt.Errorf("capacity query: %w", tc.err)
			if !errors.Is(wrapped, tc.err) {
				t.Fatal("wrapped status is not recognized by errors.Is")
			}
			var status ral.Error
			if !errors.As(wrapped, &status) || status != tc.err {
				t.Fatal("wrapped status is not recognized by errors.As")
			}
		})
	}
}

func TestUnknownError(t *testing.T) {
	for _, code := range []int{-1, 0, 8, 1000, int(^uint(0) >> 1)} {
		want := fmt.Sprintf("ral: unknown status code %d", code)
		if got := ral.Error(code).Error(); got != want {
			t.Errorf("status %d: message = %q; want %q", code, got, want)
		}
	}
}
