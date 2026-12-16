// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

#ifndef MRM_RAL_H_
#define MRM_RAL_H_

#include <stdint.h>

#ifdef __cplusplus
extern "C" {
#endif

// Stable, platform-independent result codes. Native errno/GetLastError values
// are not part of the C ABI. New codes may be added; existing values stay fixed.
typedef enum mrm_status {
  MRM_OK = 0,
  MRM_ERROR = 1,    // Unclassified failure.
  MRM_INVALID = 2,  // Invalid argument or malformed resource limit.
  MRM_NOMEM = 3,    // Allocation failed.
  MRM_NOTSUP = 4,   // The requested operation is unavailable.
  MRM_OVERFLOW = 5, // The result cannot be represented.
  MRM_IOERR = 6,    // I/O failure or invalid system response.
  MRM_PERM = 7,     // Insufficient permissions.
} mrm_status;

// Return a static, NUL-terminated message. The caller must not modify or free
// the returned string; it remains valid for the lifetime of the process.
const char *mrm_status_string(mrm_status status);

// Return MRM_OK on success or another mrm_status on failure.
// Outputs are required and are cleared on failure. No memory ownership crosses
// this ABI; exceptions must not cross it. On Linux, queries apply cgroup v2
// limits of the process's cgroup and its ancestors. Cgroup v1 is ignored.
mrm_status mrm_ral_capacity_cpu(double *capacity);
mrm_status mrm_ral_capacity_memory(uint64_t *capacity);

#ifdef __cplusplus
}
#endif

#endif // MRM_RAL_H_
