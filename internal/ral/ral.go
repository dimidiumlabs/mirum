// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

// Package ral provides native runtime queries through a C ABI.
package ral

// #include "internal/ral/include/ral.h"
import "C"

import "fmt"

// Error is a platform-independent RAL status code. It can be compared with the
// Err constants directly or with errors.Is, including through wrapped errors.
type Error int

const (
	ErrGeneric      Error = C.MRM_ERROR
	ErrInvalid      Error = C.MRM_INVALID
	ErrNoMemory     Error = C.MRM_NOMEM
	ErrNotSupported Error = C.MRM_NOTSUP
	ErrOverflow     Error = C.MRM_OVERFLOW
	ErrIO           Error = C.MRM_IOERR
	ErrPermission   Error = C.MRM_PERM
)

func (e Error) Error() string {
	// Error can hold arbitrary Go integers; only convert known error codes to
	// the native enum, avoiding invalid enum values and integer truncation.
	if e < ErrGeneric || e > ErrPermission {
		return fmt.Sprintf("ral: unknown status code %d", int(e))
	}
	return C.GoString(C.mrm_status_string(C.mrm_status(e)))
}

// CPUCapacity returns the available logical CPU capacity. On Linux it is the
// calling thread's affinity count limited by cgroup v2 quotas of the process's
// cgroup and its ancestors, and may be fractional. Cgroup v1 quotas are ignored.
// Other POSIX systems use the online CPU count when available.
func CPUCapacity() (float64, error) {
	var capacity C.double
	if status := C.mrm_ral_capacity_cpu(&capacity); status != C.MRM_OK {
		return 0, Error(status)
	}
	return float64(capacity), nil
}

// MemoryCapacity returns physical RAM in bytes, not free memory. On Linux it
// applies cgroup v2 memory limits of the process's cgroup and its ancestors.
// Cgroup v1 limits are ignored.
func MemoryCapacity() (uint64, error) {
	var capacity C.uint64_t
	if status := C.mrm_ral_capacity_memory(&capacity); status != C.MRM_OK {
		return 0, Error(status)
	}
	return uint64(capacity), nil
}
