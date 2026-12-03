# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Build Mirum's release-pinned Ansible collection."""

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
from pathlib import Path

import yaml

PLATFORMS = tuple(
    f"{os_name}-{arch}"
    for os_name in ("linux", "darwin", "windows")
    for arch in ("amd64", "arm64")
)


def release_manifest(artifacts: Path) -> tuple[str, dict]:
    version = (artifacts / "VERSION").read_text().strip()
    if not re.fullmatch(
        r"[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?", version
    ):
        raise ValueError("VERSION must contain a semantic version")

    manifest = {}
    for platform in PLATFORMS:
        os_name, arch = platform.split("-")
        filename = f"mirum-{arch}-{os_name}-{version}.tar.gz"
        path = artifacts / filename
        with tarfile.open(path, "r:gz") as archive:
            target = next(
                member
                for member in archive
                if member.name.removeprefix("./") == "TARGET"
            )

            with archive.extractfile(target) as stream:
                if stream.read().decode().strip() != f"{arch}-{os_name}":
                    raise ValueError(f"TARGET mismatch in {filename}")

        with path.open("rb") as stream:
            digest = hashlib.file_digest(stream, "sha256").hexdigest()

        manifest[platform] = {"filename": filename, "sha256": digest}

    return version, manifest


def package_collection(
    source: Path,
    files: list[Path],
    artifacts: Path,
    artifact_source: str,
    license_file: Path,
    output: Path,
) -> Path:
    if not artifact_source:
        raise ValueError("Artifact source is required")
    version, manifest = release_manifest(artifacts)
    with tempfile.TemporaryDirectory(prefix="mirum-collection-") as directory:
        root = Path(directory)
        stage = root / "source"
        stage.mkdir()
        for file in files:
            target = stage / file.relative_to(source)
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copy2(file, target)
        shutil.copy2(license_file, stage / "LICENSE")
        readme = stage / "README.md"
        readme.write_text(readme.read_text().replace("@VERSION@", version))
        (stage / "galaxy.yml").write_text(
            yaml.safe_dump(
                {
                    "name": "mirum",
                    "namespace": "dimidiumlabs",
                    "version": version,
                    "authors": ["Nikolay Govorov"],
                    "license": ["BSD-3-Clause", "MIT"],
                    "repository": "https://github.com/dimidiumlabs/mirum",
                    "readme": "README.md",
                    "description": "Manage Mirum services, space identities and secrets",
                    "documentation": f"https://dimidiumlabs.io/mirum/doc/{version}/manual/installation.html",
                    "dependencies": {"ansible.windows": ">=3.0.0"},
                },
                sort_keys=False,
            )
        )
        (stage / "roles/service/vars/release.yml").write_text(
            json.dumps(
                {
                    "_mirum_service_release_version": version,
                    "_mirum_service_release_source": artifact_source,
                    "_mirum_service_release_artifacts": manifest,
                }
            )
        )
        build_output = root / "output"
        build_output.mkdir()
        config = root / "ansible.cfg"
        config.write_text("[defaults]\n")
        env = dict(
            os.environ,
            PYTHONPATH=os.pathsep.join(sys.path),
            ANSIBLE_CONFIG=str(config),
            ANSIBLE_HOME=str(root / "home"),
        )
        subprocess.run(
            [
                sys.executable,
                "-m",
                "ansible.cli.galaxy",
                "collection",
                "build",
                str(stage),
                "--output-path",
                str(build_output),
            ],
            check=True,
            env=env,
        )
        archive = build_output / f"dimidiumlabs-mirum-{version}.tar.gz"
        output.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(archive, output)
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--files", type=Path, nargs="+", required=True)
    parser.add_argument("--artifacts", type=Path, required=True)
    parser.add_argument("--artifact-source", required=True)
    parser.add_argument("--license", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    package_collection(
        args.source,
        args.files,
        args.artifacts,
        args.artifact_source,
        args.license,
        args.output,
    )


if __name__ == "__main__":
    main()
