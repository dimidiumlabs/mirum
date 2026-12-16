// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

#ifndef MRM_RAL_CONFIG_H_
#define MRM_RAL_CONFIG_H_

// These macros describe the compilation target, not the execution host.
// All flags are defined to 0 or 1 and can be used directly in #if expressions.
// OS families may overlap: Android is also Linux; illumos is also Solaris.
// Detection alone does not imply that a native backend or toolchain exists.
#define MRM_OS_WINDOWS 0
#define MRM_OS_DARWIN 0
#define MRM_OS_LINUX 0
#define MRM_OS_ANDROID 0
#define MRM_OS_FREEBSD 0
#define MRM_OS_OPENBSD 0
#define MRM_OS_NETBSD 0
#define MRM_OS_DRAGONFLY 0
#define MRM_OS_SOLARIS 0
#define MRM_OS_ILLUMOS 0
#define MRM_OS_AIX 0
#define MRM_OS_HAIKU 0
#define MRM_OS_HURD 0
#define MRM_OS_WASI 0
#define MRM_OS_EMSCRIPTEN 0
#define MRM_OS_POSIX 0

#if defined(_WIN32)
#undef MRM_OS_WINDOWS
#define MRM_OS_WINDOWS 1
#endif

#if defined(__APPLE__) && defined(__MACH__)
#undef MRM_OS_DARWIN
#define MRM_OS_DARWIN 1
#endif

#if defined(__linux__) || defined(__ANDROID__)
#undef MRM_OS_LINUX
#define MRM_OS_LINUX 1
#endif

#if defined(__ANDROID__)
#undef MRM_OS_ANDROID
#define MRM_OS_ANDROID 1
#endif

#if defined(__FreeBSD__)
#undef MRM_OS_FREEBSD
#define MRM_OS_FREEBSD 1
#endif

#if defined(__OpenBSD__)
#undef MRM_OS_OPENBSD
#define MRM_OS_OPENBSD 1
#endif

#if defined(__NetBSD__)
#undef MRM_OS_NETBSD
#define MRM_OS_NETBSD 1
#endif

#if defined(__DragonFly__)
#undef MRM_OS_DRAGONFLY
#define MRM_OS_DRAGONFLY 1
#endif

#if (defined(__sun) && defined(__SVR4)) || defined(__illumos__)
#undef MRM_OS_SOLARIS
#define MRM_OS_SOLARIS 1
#endif

// Not all illumos toolchains distinguish themselves from Solaris.
#if defined(__illumos__)
#undef MRM_OS_ILLUMOS
#define MRM_OS_ILLUMOS 1
#endif

#if defined(_AIX)
#undef MRM_OS_AIX
#define MRM_OS_AIX 1
#endif

#if defined(__HAIKU__)
#undef MRM_OS_HAIKU
#define MRM_OS_HAIKU 1
#endif

#if defined(__GNU__) || defined(__gnu_hurd__)
#undef MRM_OS_HURD
#define MRM_OS_HURD 1
#endif

#if defined(__wasi__)
#undef MRM_OS_WASI
#define MRM_OS_WASI 1
#endif

#if defined(__EMSCRIPTEN__)
#undef MRM_OS_EMSCRIPTEN
#define MRM_OS_EMSCRIPTEN 1
#endif

// Preserve the generic POSIX fallback for all non-Windows targets, including
// unknown systems. This is a backend selection, not a POSIX conformance claim.
#if !MRM_OS_WINDOWS
#undef MRM_OS_POSIX
#define MRM_OS_POSIX 1
#endif

// Architecture flags describe the instruction-set family, not pointer width
// or byte order. For example, PPC64 covers both big- and little-endian targets.
#define MRM_ARCH_AMD64 0
#define MRM_ARCH_386 0
#define MRM_ARCH_ARM64 0
#define MRM_ARCH_ARM 0
#define MRM_ARCH_PPC64 0
#define MRM_ARCH_PPC 0
#define MRM_ARCH_MIPS64 0
#define MRM_ARCH_MIPS 0
#define MRM_ARCH_RISCV64 0
#define MRM_ARCH_RISCV32 0
#define MRM_ARCH_S390X 0
#define MRM_ARCH_S390 0
#define MRM_ARCH_LOONG64 0
#define MRM_ARCH_LOONG32 0
#define MRM_ARCH_SPARC64 0
#define MRM_ARCH_SPARC 0
#define MRM_ARCH_IA64 0
#define MRM_ARCH_WASM64 0
#define MRM_ARCH_WASM32 0

#if defined(__x86_64__) || defined(_M_X64)
#undef MRM_ARCH_AMD64
#define MRM_ARCH_AMD64 1
#endif

#if defined(__i386__) || defined(_M_IX86)
#undef MRM_ARCH_386
#define MRM_ARCH_386 1
#endif

#if defined(__aarch64__) || defined(_M_ARM64)
#undef MRM_ARCH_ARM64
#define MRM_ARCH_ARM64 1
#endif

#if defined(__arm__) || defined(_M_ARM)
#undef MRM_ARCH_ARM
#define MRM_ARCH_ARM 1
#endif

#if defined(__powerpc64__) || defined(__ppc64__)
#undef MRM_ARCH_PPC64
#define MRM_ARCH_PPC64 1
#endif

#if (defined(__powerpc__) || defined(__ppc__) || defined(_M_PPC)) && !MRM_ARCH_PPC64
#undef MRM_ARCH_PPC
#define MRM_ARCH_PPC 1
#endif

#if defined(__mips64) || defined(__mips64__)
#undef MRM_ARCH_MIPS64
#define MRM_ARCH_MIPS64 1
#endif

#if (defined(__mips__) || defined(__mips)) && !MRM_ARCH_MIPS64
#undef MRM_ARCH_MIPS
#define MRM_ARCH_MIPS 1
#endif

#if defined(__riscv) && defined(__riscv_xlen) && __riscv_xlen == 64
#undef MRM_ARCH_RISCV64
#define MRM_ARCH_RISCV64 1
#endif

#if defined(__riscv) && defined(__riscv_xlen) && __riscv_xlen == 32
#undef MRM_ARCH_RISCV32
#define MRM_ARCH_RISCV32 1
#endif

#if defined(__s390x__)
#undef MRM_ARCH_S390X
#define MRM_ARCH_S390X 1
#endif

#if defined(__s390__) && !MRM_ARCH_S390X
#undef MRM_ARCH_S390
#define MRM_ARCH_S390 1
#endif

#if defined(__loongarch__) && defined(__loongarch_grlen) && __loongarch_grlen == 64
#undef MRM_ARCH_LOONG64
#define MRM_ARCH_LOONG64 1
#endif

#if defined(__loongarch__) && defined(__loongarch_grlen) && __loongarch_grlen == 32
#undef MRM_ARCH_LOONG32
#define MRM_ARCH_LOONG32 1
#endif

#if defined(__sparc__) && (defined(__arch64__) || defined(__sparcv9) || defined(__sparc_v9__))
#undef MRM_ARCH_SPARC64
#define MRM_ARCH_SPARC64 1
#endif

#if defined(__sparc__) && !MRM_ARCH_SPARC64
#undef MRM_ARCH_SPARC
#define MRM_ARCH_SPARC 1
#endif

#if defined(__ia64__) || defined(_M_IA64)
#undef MRM_ARCH_IA64
#define MRM_ARCH_IA64 1
#endif

#if defined(__wasm64__)
#undef MRM_ARCH_WASM64
#define MRM_ARCH_WASM64 1
#endif

#if defined(__wasm32__)
#undef MRM_ARCH_WASM32
#define MRM_ARCH_WASM32 1
#endif

// Unknown architectures leave all architecture flags at zero. Generic code
// must not require an architecture-specific implementation.

#endif // MRM_RAL_CONFIG_H_
