// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package ral_test

import (
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"dimidiumlabs.io/mirum/internal/ral"
)

func affinity() ([]byte, error) {
	for size := 128; ; size *= 2 {
		mask := make([]byte, size)
		_, _, err := syscall.RawSyscall(syscall.SYS_SCHED_GETAFFINITY, 0,
			uintptr(len(mask)), uintptr(unsafe.Pointer(&mask[0])))
		if err == 0 {
			return mask, nil
		}
		if err != syscall.EINVAL {
			return nil, err
		}
	}
}

func setAffinity(mask []byte) error {
	_, _, err := syscall.RawSyscall(syscall.SYS_SCHED_SETAFFINITY, 0,
		uintptr(len(mask)), uintptr(unsafe.Pointer(&mask[0])))
	if err != 0 {
		return err
	}
	return nil
}

// Read the kernel's current limits independently of RAL, without test hooks or
// writes to the cgroup hierarchy. Unavailable files match the API's policy.
func cgroupLimits(t *testing.T, resource string) []string {
	t.Helper()
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return nil
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if !strings.HasPrefix(line, "0::") {
			continue
		}
		var limits []string
		for group := filepath.Clean("/" + strings.TrimPrefix(line, "0::")); ; group = filepath.Dir(group) {
			data, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", group, resource))
			if err == nil {
				limits = append(limits, strings.TrimSpace(string(data)))
			}
			if group == "/" {
				return limits
			}
		}
	}
	return nil
}

func TestCPUCapacityLinux(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mask, err := affinity()
	if err != nil {
		t.Fatal(err)
	}
	want := 0.0
	for _, b := range mask {
		want += float64(bits.OnesCount8(b))
	}
	for _, limit := range cgroupLimits(t, "cpu.max") {
		fields := strings.Fields(limit)
		if len(fields) != 2 {
			t.Fatalf("invalid cpu.max: %q", limit)
		}
		if fields[0] == "max" {
			continue
		}
		quota, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		period, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil || period == 0 {
			t.Fatalf("invalid cpu.max period: %q", limit)
		}
		want = math.Min(want, float64(quota)/float64(period))
	}
	got, err := ral.CPUCapacity()
	if err != nil || got != want {
		t.Fatalf("CPU capacity = %g, %v; kernel affinity/quota gives %g", got, err, want)
	}
}

func TestCPUCapacityAffinity(t *testing.T) {
	runtime.LockOSThread()
	canUnlock := true
	defer func() {
		// On restoration failure the locked goroutine exits with its OS thread,
		// rather than releasing a narrowed thread back to the runtime.
		if canUnlock {
			runtime.UnlockOSThread()
		}
	}()
	original, err := affinity()
	if err != nil {
		t.Fatal(err)
	}
	before, err := ral.CPUCapacity()
	if err != nil {
		t.Fatal(err)
	}
	narrowed := make([]byte, len(original))
	for i, b := range original {
		if b != 0 {
			narrowed[i] = b & -b
			break
		}
	}
	if err := setAffinity(narrowed); err != nil {
		t.Fatal(err)
	}
	canUnlock = false
	defer func() {
		if err := setAffinity(original); err != nil {
			t.Errorf("restoring affinity: %v", err)
			return
		}
		canUnlock = true
	}()
	got, err := ral.CPUCapacity()
	want := math.Min(before, 1)
	if err != nil || got != want {
		t.Fatalf("CPU capacity after narrowing affinity = %g, %v; want %g", got, err, want)
	}
}

func TestMemoryCapacityLinux(t *testing.T) {
	var host syscall.Sysinfo_t
	if err := syscall.Sysinfo(&host); err != nil {
		t.Fatal(err)
	}
	want := uint64(host.Totalram) * uint64(host.Unit)
	for _, limit := range cgroupLimits(t, "memory.max") {
		if limit == "max" {
			continue
		}
		value, err := strconv.ParseUint(limit, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		want = min(want, value)
	}
	got, err := ral.MemoryCapacity()
	if err != nil || got != want {
		t.Fatalf("memory capacity = %d, %v; kernel RAM/limits give %d", got, err, want)
	}
}
