#!/bin/sh
# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

set -eu

if [ "$#" -ne 1 ]; then
  printf 'Usage: %s <command>\n' "$0" >&2
  exit 2
fi

runner_lock() (
  version=$(jq -Rr 'capture("^RUNNER_VERSION = \"(?<version>[0-9]+\\.[0-9]+\\.[0-9]+)\"$")? | .version' cmd/provider-github/worker/DEPS.MODULE.bazel)
  printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$' || {
    echo 'Cannot read RUNNER_VERSION' >&2
    exit 1
  }

  temporary=$(mktemp -d)
  trap 'rm -rf -- "$temporary"' EXIT

  curl --fail --silent --show-error --location --retry 2 \
    --connect-timeout 10 --max-time 120 \
    "https://github.com/actions/runner/archive/refs/tags/v$version.tar.gz" -o "$temporary/source.tar.gz"
  archive_hash=$(sha256sum "$temporary/source.tar.gz")

  curl --fail --silent --show-error --location --retry 2 \
    --connect-timeout 10 --max-time 60 \
    "https://raw.githubusercontent.com/actions/runner/v$version/LICENSE" -o "$temporary/LICENSE"
  license_hash=$(sha256sum "$temporary/LICENSE")

  # Prepare both hashes before writing, even if subsequent patch application fails.
  updated=$(jq -Rrs --arg archive "${archive_hash%% *}" --arg license "${license_hash%% *}" '
        def update($name; $hash):
            ("(?<prefix>name = \"" + $name + "\",\\n    urls = \\[[^\\n]+\\],\\n    sha256 = \")[a-f0-9]{64}") as $pattern
            | if ([match($pattern; "g")] | length) != 1 then error("Cannot locate SHA256 for " + $name)
              else sub($pattern; "\(.prefix)\($hash)") end;
        update("actions_runner"; $archive) | update("actions_runner_license"; $license)
    ' cmd/provider-github/worker/DEPS.MODULE.bazel)
  printf '%s\n' "$updated" >cmd/provider-github/worker/DEPS.MODULE.bazel
)

cd -- "$(dirname -- "$0")/../.."
case "$1" in
python-lock)
  bazel run //tools:requirements.update
  exec bazel run //ansible:requirements.update
  ;;
python-refresh)
  bazel run //tools:requirements.update -- --upgrade
  exec bazel run //ansible:requirements.update -- --upgrade
  ;;
node-lock)
  tools/renovate/node.sh lock
  exec bazel mod deps --lockfile_mode=update
  ;;
runner-lock)
  runner_lock
  exec bazel mod deps --lockfile_mode=update
  ;;
bazel-lock)
  exec bazel mod deps --lockfile_mode=update
  ;;
bazel-refresh)
  exec bazel mod deps --lockfile_mode=refresh
  ;;
*)
  printf 'Unknown command: %s\n' "$1" >&2
  exit 2
  ;;
esac
