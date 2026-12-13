# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Build Mirum's release-pinned Ansible collection."""

import argparse
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

import yaml
from release import describe, encode, manifest, merge

PLATFORMS = tuple(
    f"{os_name}-{arch}"
    for os_name in ("linux", "darwin", "windows")
    for arch in ("amd64", "arm64")
)


REQUIRED_KINDS = ("engine", "monitor")


def release_manifest(paths: list[Path]) -> dict:
    """Merge the platform manifests pinned by the collection."""
    document = merge(paths)
    components = document["artifacts"]
    for platform in PLATFORMS:
        os_name, arch = platform.split("-")
        for kind in REQUIRED_KINDS:
            if not any(
                component["kind"] == kind
                and component["os"] == os_name
                and component["arch"] == arch
                for component in components
            ):
                raise FileNotFoundError(f"Missing {kind} archive for {platform}")

    return document


def package_collection(
    source: Path,
    files: list[Path],
    manifests: list[Path],
    artifact_source: str,
    license_file: Path,
    output: Path,
) -> Path:
    if not artifact_source:
        raise ValueError("Artifact source is required")
    document = release_manifest(manifests)
    version = document["version"]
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
        (stage / "roles/package/vars/release.yml").write_text(
            json.dumps(
                {
                    "_mirum_service_release_version": version,
                    "_mirum_service_release_source": artifact_source,
                    "_mirum_service_release_artifacts": document["artifacts"],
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
        output.mkdir(parents=True, exist_ok=True)
        published = output / f"mirum-collection-{version}.tar.gz"
        shutil.copyfile(archive, published)
    metadata = manifest(
        version,
        document["commit"],
        [describe(published, {"kind": "ansible-collection"})],
    )
    (output / "manifest-ansible.json").write_bytes(encode(metadata))
    return published


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", type=Path, required=True)
    parser.add_argument("--files", type=Path, nargs="+", required=True)
    parser.add_argument("--manifests", nargs="+", type=Path, required=True)
    parser.add_argument("--artifact-source", required=True)
    parser.add_argument("--license", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    package_collection(
        args.source,
        args.files,
        args.manifests,
        args.artifact_source,
        args.license,
        args.output,
    )


if __name__ == "__main__":
    main()
