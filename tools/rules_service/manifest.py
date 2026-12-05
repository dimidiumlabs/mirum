# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Write a component manifest, stamping the build version and commit."""

import argparse
import json
from pathlib import Path

KINDS = {"controller", "monitor", "provider"}
PLATFORMS = {"linux", "darwin", "windows"}
ARCHES = {"amd64", "arm64"}
ABIS = {"linux": {"gnu", "musl", "any"}, "darwin": {"any"}, "windows": {"any"}}


def read_status(path: Path) -> dict[str, str]:
    status = {}
    for line in path.read_text().splitlines():
        key, _, value = line.partition(" ")
        status[key] = value
    return status


def render(template: dict, status: dict[str, str]) -> dict:
    version = status.get("STABLE_MIRUM_VERSION")
    commit = status.get("STABLE_MIRUM_COMMIT")
    if not version or not commit:
        raise ValueError(
            "Workspace status must provide STABLE_MIRUM_VERSION and STABLE_MIRUM_COMMIT"
        )
    if template["kind"] not in KINDS:
        raise ValueError(f"Unknown component kind: {template['kind']}")
    if template["os"] not in PLATFORMS or template["arch"] not in ARCHES:
        raise ValueError(f"Unsupported platform: {template['os']}/{template['arch']}")
    if template["abi"] not in ABIS[template["os"]]:
        raise ValueError(f"Unsupported ABI for {template['os']}: {template['abi']}")
    manifest = {
        "schemaVersion": 1,
        "product": "mirum",
        "version": version,
        "commit": commit,
    }
    for key in ("kind", "name", "os", "arch", "abi"):
        manifest[key] = template[key]
    for part, command in sorted(template["parts"].items()):
        if part in manifest or not command:
            raise ValueError(f"Invalid component part: {part}")
        manifest[part] = {"command": command}
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--template", type=Path, required=True)
    parser.add_argument("--status", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    manifest = render(json.loads(args.template.read_text()), read_status(args.status))
    # Archives built on Windows must carry byte-identical, LF-terminated JSON.
    args.output.write_bytes((json.dumps(manifest, indent=2) + "\n").encode())


if __name__ == "__main__":
    main()
