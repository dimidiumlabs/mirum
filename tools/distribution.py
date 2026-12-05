# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Describe and assemble the release-wide files published beside the archives.

manifest: list the platform archives, named by the build jobs after their
TARGET, in the build manifest; the Ansible collection pins this list.
assemble: add the Ansible collection and documentation under their release
names, completing manifest.json, and write SHASUMS256 covering the artifacts
and the manifest, ready to be signed.
"""

import argparse
import hashlib
import json
from pathlib import Path
import re
import shutil


def read_status(path: Path) -> dict[str, str]:
    status = {}
    for line in path.read_text().splitlines():
        key, _, value = line.partition(" ")
        status[key] = value
    return status


def describe(path: Path, identity: dict) -> dict:
    with path.open("rb") as stream:
        digest = hashlib.file_digest(stream, "sha256").hexdigest()
    return {
        "filename": path.name,
        "sha256": digest,
        "size": path.stat().st_size,
        **identity,
    }


def encode(manifest: dict) -> bytes:
    # LF-terminated bytes: the manifest is signed and compared verbatim.
    return (json.dumps(manifest, indent=2) + "\n").encode()


def manifest(status: dict[str, str], version_file: Path, archives: list[Path]) -> dict:
    version = version_file.read_text().strip()
    if status.get("STABLE_MIRUM_VERSION") != version:
        raise ValueError(
            f"Stamped version {status.get('STABLE_MIRUM_VERSION')} != VERSION {version}"
        )
    commit = status.get("STABLE_MIRUM_COMMIT", "")
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Workspace status must provide the full release commit")

    artifacts = []
    for path in archives:
        # mirum-<arch>-<os>-<version>.tar.gz
        arch, os, _ = path.name.removeprefix("mirum-").split("-", 2)
        artifacts.append(describe(path, {"kind": "archive", "os": os, "arch": arch}))
    return {
        "schemaVersion": 1,
        "product": "mirum",
        "version": version,
        "commit": commit,
        "artifacts": artifacts,
    }


def assemble(manifest_file: Path, collection: Path, docs: Path, output: Path):
    release = json.loads(manifest_file.read_text())
    version = release["version"]
    output.mkdir(parents=True, exist_ok=True)
    artifacts = list(release["artifacts"])
    published = output / f"ansible-collection-{version}.tar.gz"
    shutil.copyfile(collection, published)
    artifacts.append(describe(published, {"kind": "ansible-collection"}))
    documentation = docs / f"mirum-docs-{version}.tar.gz"
    published = output / documentation.name
    shutil.copyfile(documentation, published)
    artifacts.append(describe(published, {"kind": "documentation"}))

    artifacts.sort(key=lambda artifact: artifact["filename"])
    names = [artifact["filename"] for artifact in artifacts]
    if len(set(names)) != len(names):
        raise ValueError("Duplicate release artifact")
    manifest_bytes = encode({**release, "artifacts": artifacts})
    (output / "manifest.json").write_bytes(manifest_bytes)
    sums = {artifact["filename"]: artifact["sha256"] for artifact in artifacts}
    sums["manifest.json"] = hashlib.sha256(manifest_bytes).hexdigest()
    (output / "SHASUMS256").write_bytes(
        "".join(f"{sums[name]}  {name}\n" for name in sorted(sums)).encode()
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    describe_release = commands.add_parser("manifest")
    describe_release.add_argument("--status", type=Path, required=True)
    describe_release.add_argument("--version", type=Path, required=True)
    describe_release.add_argument("--output", type=Path, required=True)
    describe_release.add_argument("archives", type=Path, nargs="+")
    complete = commands.add_parser("assemble")
    complete.add_argument("--manifest", type=Path, required=True)
    complete.add_argument("--collection", type=Path, required=True)
    complete.add_argument("--docs", type=Path, required=True)
    complete.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if args.command == "manifest":
        release = manifest(
            read_status(args.status), args.version, sorted(args.archives)
        )
        args.output.write_bytes(encode(release))
    else:
        assemble(args.manifest, args.collection, args.docs, args.output)


if __name__ == "__main__":
    main()
