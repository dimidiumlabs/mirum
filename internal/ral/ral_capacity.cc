// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

#include "config.h"

#if MRM_OS_LINUX && !defined(_GNU_SOURCE)
#define _GNU_SOURCE
#endif

#include "ral.h"

#include <algorithm>
#include <cerrno>
#include <charconv>
#include <cstdlib>
#include <filesystem>
#include <fstream>
#include <iterator>
#include <limits>
#include <memory>
#include <new>
#include <sstream>
#include <string>
#include <string_view>

#if MRM_OS_POSIX
#include <unistd.h>
#endif

#if MRM_OS_WINDOWS
#ifndef NOMINMAX
#define NOMINMAX
#endif
#include <windows.h>
#elif MRM_OS_DARWIN
#include <sys/sysctl.h>
#elif MRM_OS_LINUX
#include <sched.h>
#include <sys/sysinfo.h>
#endif

namespace {
#if MRM_OS_WINDOWS
mrm_status system_error(DWORD error) {
  switch (error) {
  case ERROR_INVALID_PARAMETER:
    return MRM_INVALID;
  case ERROR_NOT_ENOUGH_MEMORY:
  case ERROR_OUTOFMEMORY:
    return MRM_NOMEM;
  case ERROR_NOT_SUPPORTED:
  case ERROR_CALL_NOT_IMPLEMENTED:
    return MRM_NOTSUP;
  case ERROR_ARITHMETIC_OVERFLOW:
    return MRM_OVERFLOW;
  case ERROR_READ_FAULT:
  case ERROR_WRITE_FAULT:
  case ERROR_GEN_FAILURE:
    return MRM_IOERR;
  case ERROR_ACCESS_DENIED:
  case ERROR_PRIVILEGE_NOT_HELD:
    return MRM_PERM;
  default:
    return MRM_ERROR;
  }
}
#else
mrm_status system_error(int error) {
  switch (error) {
  case EINVAL:
    return MRM_INVALID;
  case ENOMEM:
    return MRM_NOMEM;
  case ENOTSUP:
  case ENOSYS:
    return MRM_NOTSUP;
  case EOVERFLOW:
    return MRM_OVERFLOW;
  case EIO:
    return MRM_IOERR;
  case EACCES:
  case EPERM:
    return MRM_PERM;
  default:
    return MRM_ERROR;
  }
}
#endif

[[maybe_unused]]
bool read_file(const std::filesystem::path &path, std::string *data) {
  std::ifstream file(path);
  if (!file)
    return false;
  data->assign(std::istreambuf_iterator<char>(file), {});
  return !file.bad();
}

[[maybe_unused]]
bool parse_uint64(std::string_view text, uint64_t *value) {
  if (text.empty())
    return false;
  const auto result =
      std::from_chars(text.data(), text.data() + text.size(), *value);
  return result.ec == std::errc{} && result.ptr == text.data() + text.size();
}

[[maybe_unused]]
std::string_view trim(std::string_view text) {
  const auto first = text.find_first_not_of(" \t\r\n\v\f");
  if (first == std::string_view::npos)
    return {};
  const auto last = text.find_last_not_of(" \t\r\n\v\f");
  return text.substr(first, last - first + 1);
}

#if MRM_OS_POSIX

[[maybe_unused]]
mrm_status positive_sysconf(int name, uint64_t *value) {
  errno = 0;
  const long result = sysconf(name);
  if (result < 0) {
    // An unknown selector or an indeterminate value means this query is absent.
    if (errno == 0 || errno == EINVAL)
      return MRM_NOTSUP;
    return system_error(errno);
  }
  if (result == 0)
    return MRM_IOERR;
  *value = static_cast<uint64_t>(result);
  return MRM_OK;
}

#endif

#if MRM_OS_LINUX

bool process_cgroup(std::string *group) {
  std::ifstream file("/proc/self/cgroup");
  for (std::string line; std::getline(file, line);) {
    if (line.compare(0, 3, "0::") == 0) {
      *group = line.substr(3);
      return true;
    }
  }
  // Preserve the previous behavior for unavailable procfs or cgroup v1.
  return false;
}

std::filesystem::path cgroup_directory(const std::string &root,
                                       const std::filesystem::path &group) {
  // relative_path prevents an absolute group from discarding the fixture/root.
  return std::filesystem::path(root) / group.relative_path();
}

mrm_status cgroup_cpu_capacity(const std::string &root,
                               const std::string &group, double *capacity) {
  double value = *capacity;
  *capacity = 0;
  auto current = std::filesystem::path("/" + group).lexically_normal();
  for (;;) {
    std::string data;
    if (read_file(cgroup_directory(root, current) / "cpu.max", &data)) {
      std::istringstream fields(data);
      std::string quota, period, extra;
      if (!(fields >> quota >> period) || (fields >> extra))
        return MRM_INVALID;
      if (quota != "max") {
        uint64_t quota_value = 0, period_value = 0;
        if (!parse_uint64(quota, &quota_value) ||
            !parse_uint64(period, &period_value) || period_value == 0)
          return MRM_INVALID;
        value =
            std::min(value, static_cast<double>(quota_value) / period_value);
      }
    }
    // As before, unavailable controller files are skipped at each level.
    if (current == current.root_path())
      break;
    current = current.parent_path();
  }
  *capacity = value;
  return MRM_OK;
}

mrm_status cgroup_memory_capacity(const std::string &root,
                                  const std::string &group,
                                  uint64_t *capacity) {
  uint64_t value = *capacity;
  *capacity = 0;
  auto current = std::filesystem::path("/" + group).lexically_normal();
  for (;;) {
    std::string data;
    if (read_file(cgroup_directory(root, current) / "memory.max", &data)) {
      const auto text = trim(data);
      if (text != "max") {
        uint64_t limit = 0;
        if (!parse_uint64(text, &limit))
          return MRM_INVALID;
        value = std::min(value, limit);
      }
    }
    if (current == current.root_path())
      break;
    current = current.parent_path();
  }
  *capacity = value;
  return MRM_OK;
}
#endif

mrm_status host_cpu_capacity(double *capacity) {
#if MRM_OS_WINDOWS
  // Match Go's process-affinity query, including its processor-group fallback.
  DWORD_PTR process_mask = 0, system_mask = 0;
  if (GetProcessAffinityMask(GetCurrentProcess(), &process_mask,
                             &system_mask)) {
    unsigned count = 0;
    for (; process_mask != 0; process_mask &= process_mask - 1)
      ++count;
    if (count != 0) {
      *capacity = count;
      return MRM_OK;
    }
  }
  SYSTEM_INFO info{};
  GetSystemInfo(&info);
  if (info.dwNumberOfProcessors == 0)
    return MRM_IOERR;
  *capacity = info.dwNumberOfProcessors;
  return MRM_OK;
#elif MRM_OS_DARWIN
  int count = 0;
  size_t size = sizeof(count);
  if (sysctlbyname("hw.ncpu", &count, &size, nullptr, 0) != 0)
    return system_error(errno);
  if (size != sizeof(count) || count <= 0)
    return MRM_IOERR;
  *capacity = count;
  return MRM_OK;
#elif MRM_OS_LINUX
  // The kernel affinity mask can exceed CPU_SETSIZE. Retry with a larger set.
  for (size_t size = sizeof(cpu_set_t);; size *= 2) {
    std::unique_ptr<void, decltype(&std::free)> mask(std::calloc(1, size),
                                                     &std::free);
    if (!mask)
      return MRM_NOMEM;
    if (sched_getaffinity(0, size, static_cast<cpu_set_t *>(mask.get())) == 0) {
      const int count = CPU_COUNT_S(size, static_cast<cpu_set_t *>(mask.get()));
      if (count <= 0)
        return MRM_IOERR;
      *capacity = count;
      break;
    }
    const int error = errno;
    if (error != EINVAL)
      return system_error(error);
    if (size > std::numeric_limits<size_t>::max() / 2)
      return MRM_NOMEM;
  }
  std::string group;
  if (process_cgroup(&group)) {
    const mrm_status status =
        cgroup_cpu_capacity("/sys/fs/cgroup", group, capacity);
    if (status != MRM_OK)
      return status;
  }
  return MRM_OK;
#elif defined(_SC_NPROCESSORS_ONLN)
  uint64_t count = 0;
  const mrm_status status = positive_sysconf(_SC_NPROCESSORS_ONLN, &count);
  if (status != MRM_OK)
    return status;
  *capacity = static_cast<double>(count);
  return MRM_OK;
#else
  (void)capacity;
  return MRM_NOTSUP;
#endif
}

mrm_status host_memory_capacity(uint64_t *capacity) {
#if MRM_OS_WINDOWS
  MEMORYSTATUSEX status{};
  status.dwLength = sizeof(status);
  if (!GlobalMemoryStatusEx(&status))
    return system_error(GetLastError());
  *capacity = status.ullTotalPhys;
#elif MRM_OS_DARWIN
  uint64_t bytes = 0;
  size_t size = sizeof(bytes);
  if (sysctlbyname("hw.memsize", &bytes, &size, nullptr, 0) != 0)
    return system_error(errno);
  if (size != sizeof(bytes))
    return MRM_IOERR;
  *capacity = bytes;
#elif MRM_OS_LINUX
  struct sysinfo info{};
  if (sysinfo(&info) != 0)
    return system_error(errno);
  if (info.mem_unit == 0)
    return MRM_IOERR;
  if (info.totalram > std::numeric_limits<uint64_t>::max() / info.mem_unit)
    return MRM_OVERFLOW;
  *capacity = static_cast<uint64_t>(info.totalram) * info.mem_unit;
  std::string group;
  if (process_cgroup(&group)) {
    const mrm_status status =
        cgroup_memory_capacity("/sys/fs/cgroup", group, capacity);
    if (status != MRM_OK)
      return status;
  }
#elif defined(_SC_PHYS_PAGES) && defined(_SC_PAGESIZE)
  uint64_t pages = 0, page_size = 0;
  mrm_status status = positive_sysconf(_SC_PHYS_PAGES, &pages);
  if (status != MRM_OK)
    return status;
  status = positive_sysconf(_SC_PAGESIZE, &page_size);
  if (status != MRM_OK)
    return status;
  if (pages > std::numeric_limits<uint64_t>::max() / page_size)
    return MRM_OVERFLOW;
  *capacity = pages * page_size;
  return MRM_OK;
#else
  (void)capacity;
  return MRM_NOTSUP;
#endif
  return MRM_OK;
}
} // namespace

extern "C" mrm_status mrm_ral_capacity_cpu(double *capacity) {
  if (capacity == nullptr)
    return MRM_INVALID;
  *capacity = 0;
  try {
    double value = 0;
    const mrm_status status = host_cpu_capacity(&value);
    if (status != MRM_OK)
      return status;
    *capacity = value;
    return MRM_OK;
  } catch (const std::bad_alloc &) {
    return MRM_NOMEM;
  } catch (...) {
    return MRM_ERROR;
  }
}

extern "C" mrm_status mrm_ral_capacity_memory(uint64_t *capacity) {
  if (capacity == nullptr)
    return MRM_INVALID;
  *capacity = 0;
  try {
    uint64_t value = 0;
    const mrm_status status = host_memory_capacity(&value);
    if (status != MRM_OK)
      return status;
    *capacity = value;
    return MRM_OK;
  } catch (const std::bad_alloc &) {
    return MRM_NOMEM;
  } catch (...) {
    return MRM_ERROR;
  }
}
