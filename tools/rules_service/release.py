# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Collect the component archives of one platform under their release names.

Each archive is named after the identity in its own manifest.json, so the name
always matches what an installer verifies. The output directory also holds the
release version, ready to be merged with the other platforms' directories.
"""

import argparse
import json
from pathlib import Path
import shutil
import tarfile

from manifest import read_status


def read_component(path: Path) -> dict:
    with tarfile.open(path, "r:gz") as archive:
        for member in archive:
            if member.isfile() and member.name.removeprefix("./") == "manifest.json":
                with archive.extractfile(member) as stream:
                    return json.load(stream)
    raise ValueError(f"Missing manifest.json in {path}")


def release_name(component: dict) -> str:
    kind, name = component["kind"], component["name"]
    slug = kind if name == kind else f"{kind}-{name}"
    return (
        f"mirum-{slug}-{component['os']}-{component['arch']}-"
        f"{component['abi']}-{component['version']}.tar.gz"
    )


def collect(archives: list[Path], version: str, os: str, arch: str, output: Path):
    names = set()
    output.mkdir(parents=True, exist_ok=True)
    for path in archives:
        component = read_component(path)
        if component.get("schemaVersion") != 1 or component.get("product") != "mirum":
            raise ValueError(f"Unsupported component manifest in {path}")
        if component.get("version") != version:
            raise ValueError(f"Version mismatch in {path}: {component.get('version')}")
        if (component.get("os"), component.get("arch")) != (os, arch):
            raise ValueError(f"Platform mismatch in {path}: expected {os}/{arch}")
        name = release_name(component)
        if name in names:
            raise ValueError(f"Duplicate component archive: {name}")
        names.add(name)
        shutil.copyfile(path, output / name)

    # LF-terminated bytes keep Windows output identical to other platforms.
    (output / "VERSION").write_bytes(f"{version}\n".encode())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--status", type=Path, required=True)
    parser.add_argument("--os", required=True)
    parser.add_argument("--arch", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("archives", type=Path, nargs="+")
    args = parser.parse_args()
    version = read_status(args.status).get("STABLE_MIRUM_VERSION")
    if not version:
        raise ValueError("Workspace status must provide STABLE_MIRUM_VERSION")
    collect(args.archives, version, args.os, args.arch, args.output)


if __name__ == "__main__":
    main()
