# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Describe artifacts and merge release manifests without reading remote archives."""

import argparse
import hashlib
import json
from pathlib import Path
import re


PROTOCOL = 1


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


def manifest(
    version: str, commit: str, artifacts: list[dict], product: str = "mirum"
) -> dict:
    if not re.fullmatch(r"[a-z][a-z0-9]*(-[a-z0-9]+)*", product):
        raise ValueError(f"Invalid product: {product}")
    if not re.fullmatch(
        r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?", version
    ):
        raise ValueError("Release manifest must contain a semantic version")
    if not re.fullmatch(r"[0-9a-f]{40}", commit):
        raise ValueError("Release manifest must contain the full source commit")
    if not artifacts:
        raise ValueError("Empty release manifest")

    names = set()
    identities = set()
    for artifact in artifacts:
        name = artifact["filename"]
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+_-]*\.tar\.gz", name):
            raise ValueError(f"Invalid artifact filename: {name}")
        if name in names:
            raise ValueError(f"Duplicate artifact filename: {name}")
        names.add(name)
        if not re.fullmatch(r"[0-9a-f]{64}", artifact["sha256"]):
            raise ValueError(f"Invalid SHA-256 for {name}")
        if type(artifact["size"]) is not int or artifact["size"] <= 0:
            raise ValueError(f"Invalid size for {name}")

        kind = artifact["kind"]
        if kind in ("engine", "monitor", "driver"):
            identity = (
                kind,
                artifact["name"],
                artifact["os"],
                artifact["arch"],
                artifact["abi"],
            )
        else:
            identity = (kind,)
        if identity in identities:
            raise ValueError(f"Duplicate artifact identity: {identity}")
        identities.add(identity)
    return {
        "schemaVersion": 2,
        "product": product,
        "protocol": PROTOCOL,
        "version": version,
        "commit": commit,
        "artifacts": sorted(artifacts, key=lambda item: item["filename"]),
    }


def merge(paths: list[Path], product: str = "mirum") -> dict:
    if not paths:
        raise ValueError("No release manifests")
    artifacts = []
    for path in paths:
        document = json.loads(path.read_bytes())
        if (
            document.get("schemaVersion") != 2
            or document.get("product") != product
            or type(document.get("protocol")) is not int
            or document["protocol"] != PROTOCOL
        ):
            raise ValueError(f"Unsupported release manifest: {path}")
        if not document["artifacts"]:
            raise ValueError(f"Empty manifest: {path}")
        if not artifacts:
            version, commit = document["version"], document["commit"]
        elif (document["version"], document["commit"]) != (version, commit):
            raise ValueError(f"Version or commit mismatch in {path}")
        artifacts.extend(document["artifacts"])
    return manifest(version, commit, artifacts, product)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--product", required=True)
    parser.add_argument("--status", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("manifests", type=Path, nargs="+")
    args = parser.parse_args()
    document = merge(args.manifests, args.product)
    status = read_status(args.status)
    if (document["version"], document["commit"]) != (
        status["STABLE_MIRUM_VERSION"],
        status["STABLE_MIRUM_COMMIT"],
    ):
        raise ValueError("Release version or commit differs from workspace status")
    args.output.mkdir(parents=True, exist_ok=True)
    (args.output / "manifest.json").write_bytes(encode(document))


if __name__ == "__main__":
    main()
