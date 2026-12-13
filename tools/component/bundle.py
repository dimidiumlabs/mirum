# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Collect the component archives of one platform under their release names.

Each component produces <prefix>.tar.gz. Its manifest provides the platform,
ABI and version. The platform manifest records the final filenames.
"""

import argparse
import json
from pathlib import Path
import re
import shutil
import tarfile

from release import PROTOCOL, describe, encode, manifest, read_status


def read_component(path: Path) -> dict:
    with tarfile.open(path, "r:gz") as archive:
        for member in archive:
            if member.isfile() and member.name.removeprefix("./") == "manifest.json":
                with archive.extractfile(member) as stream:
                    return json.load(stream)
    raise ValueError(f"Missing manifest.json in {path}")


def archive_name(prefix: str, component: dict) -> str:
    if not re.fullmatch(r"[a-z][a-z0-9-]*", prefix):
        raise ValueError(f"Invalid archive prefix: {prefix}")
    return (
        f"{prefix}-{component['os']}-{component['arch']}-"
        f"{component['abi']}-{component['version']}.tar.gz"
    )


def collect(
    archives: list[Path],
    version: str,
    os: str,
    arch: str,
    output: Path,
    commit: str,
    product: str,
):
    names = set()
    artifacts = []
    output.mkdir(parents=True, exist_ok=True)
    for path in archives:
        component = read_component(path)
        if component.get("schemaVersion") != 1 or component.get("product") != product:
            raise ValueError(f"Unsupported component manifest in {path}")
        if (
            type(component.get("protocol")) is not int
            or component["protocol"] != PROTOCOL
        ):
            raise ValueError(f"Protocol mismatch in {path}")
        if component.get("version") != version:
            raise ValueError(f"Version mismatch in {path}: {component.get('version')}")
        if component["commit"] != commit:
            raise ValueError(f"Commit mismatch in {path}")
        if (component.get("os"), component.get("arch")) != (os, arch):
            raise ValueError(f"Platform mismatch in {path}: expected {os}/{arch}")
        name = archive_name(path.name.removesuffix(".tar.gz"), component)
        if name in names:
            raise ValueError(f"Duplicate component archive: {name}")
        names.add(name)
        shutil.copyfile(path, output / name)
        identity = {
            key: component[key] for key in ("kind", "name", "os", "arch", "abi")
        }
        artifacts.append(describe(output / name, identity))

    (output / f"manifest-{os}-{arch}.json").write_bytes(
        encode(manifest(version, commit, artifacts, product))
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--product", required=True)
    parser.add_argument("--status", type=Path, required=True)
    parser.add_argument("--os", required=True)
    parser.add_argument("--arch", required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("archives", type=Path, nargs="+")
    args = parser.parse_args()
    status = read_status(args.status)
    collect(
        args.archives,
        status["STABLE_MIRUM_VERSION"],
        args.os,
        args.arch,
        args.output,
        status["STABLE_MIRUM_COMMIT"],
        args.product,
    )


if __name__ == "__main__":
    main()
