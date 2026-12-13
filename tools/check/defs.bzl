# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Package-local checks and repository-wide formatting."""

load("@aspect_rules_lint//format:defs.bzl", "format_multirun", "format_test")
load(":linter.bzl", "BUILDIFIER_ARGS", "buildifier_test", "shellcheck_test")

_GO = {
    "go": "//tools/check:gofmt",
}

_PYTHON = {
    "python": "//tools/check:ruff",
    "python_check_args": ["format", "--check", "--diff", "--no-cache", "--config=tools/check/ruff.toml"],
    "python_fix_args": ["format", "--no-cache", "--config=tools/check/ruff.toml"],
}

_SHELL = {
    "shell": "@aspect_rules_lint//format:shfmt",
    "shell_check_args": ["--diff", "-i", "2"],
    "shell_fix_args": ["-w", "-i", "2"],
}

def check(
        name = "check",
        bazel = ["BUILD.bazel", "*.bzl"],
        sh = [],
        go = ["*.go"],
        py = ["*.py"],
        deps = []):
    """Declare local checks and aggregate child packages in :check.

    Args:
        name: Name of the package check suite.
        bazel: Starlark and Bazel file patterns.
        sh: POSIX shell script patterns.
        go: Go source patterns across all platforms.
        py: Python source patterns.
        deps: Child packages to include, e.g. ["//engine/internal"].
    """
    if not native.package_name():
        format_multirun(
            name = "format",
            tags = ["manual"],
            disable_git_attribute_checks = True,
            starlark = "//tools/check:buildifier",
            starlark_check_args = ["-mode=check"] + BUILDIFIER_ARGS,
            starlark_fix_args = ["-mode=fix"] + BUILDIFIER_ARGS,
            **(_GO | _PYTHON | _SHELL)
        )

    tests = [package + ":check" for package in deps]
    starlark = native.glob(bazel, allow_empty = True)
    if starlark:
        # Buildifier checks formatting and lint warnings in one invocation.
        native.filegroup(
            name = "bazel_sources",
            srcs = starlark,
            tags = ["manual", "lint-with-buildifier"],
        )
        buildifier_test(name = "lint_starlark", srcs = [":bazel_sources"], size = "small")
        tests.append(":lint_starlark")

    for language, patterns, formatter in [
        ("go", go, _GO),
        ("python", py, _PYTHON),
        ("shell", sh, _SHELL),
    ]:
        files = native.glob(patterns, allow_empty = True)
        if not files:
            continue
        if language == "shell":
            native.filegroup(name = "sh_sources", srcs = files, tags = ["manual"])
            shellcheck_test(name = "lint_shell", srcs = [":sh_sources"], size = "small")
            tests.append(":lint_shell")
        if language == "python":
            # Include the config in the sandbox. Aspect filters inputs by language.
            files.append("//tools/check:ruff.toml")

        format_name = "format_" + language
        format_test(
            name = format_name,
            srcs = files,
            size = "small",
            fix_target = "//:format",
            disable_git_attribute_checks = True,
            **formatter
        )
        tests.append(":" + format_name)

    native.test_suite(name = name, tests = tests)
