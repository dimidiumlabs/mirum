// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

#include "ral.h"

extern "C" const char *mrm_status_string(mrm_status status) {
  switch (status) {
  case MRM_OK:
    return "ral: success";
  case MRM_ERROR:
    return "ral: operation failed";
  case MRM_INVALID:
    return "ral: invalid argument or resource limit";
  case MRM_NOMEM:
    return "ral: out of memory";
  case MRM_NOTSUP:
    return "ral: operation not supported";
  case MRM_OVERFLOW:
    return "ral: result overflow";
  case MRM_IOERR:
    return "ral: I/O error";
  case MRM_PERM:
    return "ral: permission denied";
  default:
    return "ral: unknown status code";
  }
}
