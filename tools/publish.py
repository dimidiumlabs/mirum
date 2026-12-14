# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Publish a packaged mirum release staged in dist/release.

Each command publishes the release to one destination and derives the channel
from GITHUB_REF: main publishes the rolling dev build, a v<version> tag the
stable release. Run the built binary from the repository root, not through
bazel run, so that credentials never reach Bazel.

  s3      upload immutable build files to the mirror and promote the channel
  github  publish the dev prerelease or the stable GitHub release
  galaxy  publish the stable Ansible collection to Ansible Galaxy

Publish to S3 first: on retries it keeps the mirror's existing signature and
writes it back, so every destination receives the same manifest.json.asc.
"""

import argparse
import contextlib
import hashlib
import json
import mimetypes
import os
import re
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

import boto3
from botocore.exceptions import BotoCoreError, ClientError
from python.runfiles import runfiles

IMMUTABLE = "public, max-age=31536000, immutable"
INDEX_CACHE = "public, max-age=60, must-revalidate"
RESERVED = {"manifest.json", "manifest.json.asc", "VERSION"}
SIGNED = ["manifest.json.asc", "manifest.json"]
GALAXY_URL = "https://galaxy.ansible.com/"


def require(name):
    value = os.environ.get(name)
    if not value:
        raise ValueError(f"{name} is required")
    return value


def digest(data):
    return hashlib.sha256(data).hexdigest()


def version_key(version):
    match = re.fullmatch(
        r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"
        r"(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?"
        r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?",
        version,
    )
    if not match:
        raise ValueError(f"Invalid version: {version}")
    prerelease = match[4]
    identifiers = ()
    if prerelease is not None:
        parts = prerelease.split(".")
        if any(not p or (p.isdigit() and len(p) > 1 and p[0] == "0") for p in parts):
            raise ValueError(f"Invalid prerelease: {version}")
        identifiers = tuple((0, int(p)) if p.isdigit() else (1, p) for p in parts)
    return tuple(int(match[i]) for i in (1, 2, 3)), prerelease is None, identifiers


class Storage:
    def __init__(self):
        self.bucket = require("S3_BUCKET")
        self.client = boto3.client(
            "s3",
            endpoint_url=require("S3_ENDPOINT"),
            aws_access_key_id=require("S3_ACCESS_KEY_ID"),
            aws_secret_access_key=require("S3_SECRET_ACCESS_KEY"),
            region_name="auto",
        )

    def read_versioned(self, key):
        try:
            response = self.client.get_object(Bucket=self.bucket, Key=key)
            return response["Body"].read(), response["ETag"]
        except ClientError as error:
            if error.response["Error"]["Code"] in {"404", "NoSuchKey", "NotFound"}:
                return None, None
            raise

    def read(self, key):
        return self.read_versioned(key)[0]

    @staticmethod
    def conflict(error):
        return error.response["Error"]["Code"] in {
            "409",
            "412",
            "ConditionalRequestConflict",
            "PreconditionFailed",
        }

    def immutable(self, key, data, content_type):
        # Conditional creation is required even after a read: another publisher
        # may have created this object in the meantime.
        try:
            self.client.put_object(
                Bucket=self.bucket,
                Key=key,
                Body=data,
                IfNoneMatch="*",
                ContentType=content_type,
                CacheControl=IMMUTABLE,
                Metadata={"sha256": digest(data)},
            )
        except ClientError as error:
            if not self.conflict(error):
                raise
            if self.read(key) != data:
                raise ValueError(
                    f"Immutable object has different content: {key}"
                ) from None


def parse_manifest(raw):
    manifest = json.loads(raw)
    if (
        manifest["schemaVersion"] != 2
        or not re.fullmatch(r"[a-z][a-z0-9]*(-[a-z0-9]+)*", manifest["product"])
        or type(manifest["protocol"]) is not int
        or manifest["protocol"] < 1
    ):
        raise ValueError("Unsupported build manifest")
    version_key(manifest["version"])
    if not re.fullmatch(r"[0-9a-fA-F]{40}", manifest["commit"]):
        raise ValueError("Manifest must contain the full source commit")
    artifact_names(manifest)
    return manifest


def artifact_names(manifest):
    names = []
    for artifact in manifest["artifacts"]:
        name = artifact["filename"]
        if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9.+_-]*", name):
            raise ValueError(f"Invalid artifact filename: {name}")
        if name in names or name in RESERVED:
            raise ValueError(f"Duplicate or reserved artifact filename: {name}")
        names.append(name)
    if not names:
        raise ValueError("Manifest has no artifacts")
    return names


def release_ref(version, ref):
    """Return the channel and GitHub release tag a Git ref publishes."""
    if ref == "refs/heads/main":
        return "dev", "dev"
    if ref == f"refs/tags/v{version}":
        return "stable", f"v{version}"
    raise ValueError(f"Ref {ref or '(none)'} does not publish version {version}")


def read_index(storage, product):
    raw, etag = storage.read_versioned(f"{product}/index.json")
    if raw is None:
        return {"schemaVersion": 1, "channels": {}, "versions": []}, etag
    index = json.loads(raw)
    if (
        index["schemaVersion"] != 1
        or not isinstance(index["channels"], dict)
        or not isinstance(index["versions"], list)
        or not isinstance(index.get("protocols", {}), dict)
    ):
        raise ValueError("Unsupported publication index")
    for version in index["versions"]:
        version_key(version)
    for channels in [index["channels"], *index.get("protocols", {}).values()]:
        if not isinstance(channels, dict) or any(
            channel not in {"stable", "dev"} or version not in index["versions"]
            for channel, version in channels.items()
        ):
            raise ValueError("Index channels must reference listed versions")
    return index, etag


def update_index(storage, manifest, channel=None):
    product, version = manifest["product"], manifest["version"]
    for _ in range(8):
        index, etag = read_index(storage, product)
        previous = json.dumps(index, sort_keys=True)
        index["versions"] = sorted(
            set(index["versions"]) | {version},
            key=lambda version: (version_key(version), version),
            reverse=True,
        )
        targets = []
        if channel:
            targets.append(index["channels"])
            protocols = index.setdefault("protocols", {})
            targets.append(protocols.setdefault(str(manifest["protocol"]), {}))
        for channels in targets:
            current = channels.get(channel)
            if current is not None:
                old, new = version_key(current), version_key(version)
                if old > new:
                    continue
                if old == new and current != version:
                    raise ValueError(
                        f"Channel {channel} has a different build with equal version precedence"
                    )
            channels[channel] = version
        if etag is not None and json.dumps(index, sort_keys=True) == previous:
            return index
        condition = {"IfMatch": etag} if etag is not None else {"IfNoneMatch": "*"}
        try:
            storage.client.put_object(
                Bucket=storage.bucket,
                Key=f"{product}/index.json",
                Body=(json.dumps(index, indent=2, sort_keys=True) + "\n").encode(),
                ContentType="application/json",
                CacheControl=INDEX_CACHE,
                **condition,
            )
            return index
        except ClientError as error:
            if not storage.conflict(error):
                raise
            # Re-read and merge: stable and dev publishers share this object.
    raise ValueError("Publication index keeps changing; retry publication")


def verify_signature(directory, keyring):
    subprocess.run(
        [
            "gpg",
            "--homedir",
            str(keyring),
            "--batch",
            "--verify",
            str(directory / "manifest.json.asc"),
            str(directory / "manifest.json"),
        ],
        check=True,
        env={"PATH": os.environ["PATH"]},
    )


def publish(storage, directory, manifest, keyring):
    if keyring is None:
        raise ValueError("--keyring is required when uploading a build")
    verify_signature(directory, keyring)
    prefix = f"{manifest['product']}/builds/{manifest['version']}"
    names = artifact_names(manifest)
    for artifact in manifest["artifacts"]:
        name = artifact["filename"]
        data = (directory / name).read_bytes()
        if len(data) != artifact["size"] or digest(data) != artifact["sha256"]:
            raise ValueError(f"Artifact does not match manifest: {name}")
    names.append("manifest.json")

    # Check existing objects before uploading anything. Retain the first valid
    # signature: signing the same manifest again can produce different bytes.
    for name in names:
        existing = storage.read(f"{prefix}/{name}")
        if existing is not None and existing != (directory / name).read_bytes():
            raise ValueError(f"Immutable object has different content: {prefix}/{name}")
    signature_key = f"{prefix}/manifest.json.asc"
    signature = storage.read(signature_key)
    if signature is None:
        try:
            storage.immutable(
                signature_key,
                (directory / "manifest.json.asc").read_bytes(),
                "application/pgp-signature",
            )
        except ValueError:
            # Another publisher may have won creation with an equally valid signature.
            signature = storage.read(signature_key)
            if signature is None:
                raise
        else:
            signature = storage.read(signature_key)
    (directory / "manifest.json.asc").write_bytes(signature)
    verify_signature(directory, keyring)
    for name in names:
        content_type = (
            "application/gzip"
            if name.endswith(".tar.gz")
            else mimetypes.guess_type(name)[0] or "text/plain"
        )
        storage.immutable(
            f"{prefix}/{name}", (directory / name).read_bytes(), content_type
        )
    update_index(storage, manifest)
    print(f"Published {prefix}")


def promote(storage, channel, manifest, raw_manifest):
    if (
        storage.read(
            f"{manifest['product']}/builds/{manifest['version']}/manifest.json"
        )
        != raw_manifest
    ):
        raise ValueError("Build manifest must be published before promoting a channel")
    index = update_index(storage, manifest, channel)
    print(f"Channel {channel}: {index['channels'][channel]}")


@contextlib.contextmanager
def signing_keyring(public_url, key_id):
    """Yield an isolated GnuPG home holding the published signing key."""
    with tempfile.TemporaryDirectory(prefix="mirum-keyring-") as home:
        env = {"PATH": os.environ["PATH"]}
        try:
            url = f"{public_url.rstrip('/')}/packages.gpg"
            with urllib.request.urlopen(url, timeout=60) as response:
                key = response.read()
            gpg = ["gpg", "--homedir", home, "--batch"]
            subprocess.run([*gpg, "--import"], input=key, check=True, env=env)
            listed = subprocess.run(
                [*gpg, "--list-keys", key_id],
                stdout=subprocess.DEVNULL,
                check=False,
                env=env,
            )
            if listed.returncode != 0:
                raise ValueError(f"Published signing key is not {key_id}")
            yield Path(home)
        finally:
            subprocess.run(
                ["gpgconf", "--homedir", home, "--kill", "gpg-agent"],
                check=False,
                env=env,
            )


def publish_s3(directory, manifest, raw_manifest, channel):
    product = manifest["product"]
    storage = Storage()
    index, _ = read_index(storage, product)
    if channel == "dev":
        current = index["channels"].get("dev")
        if current is not None:
            old, new = version_key(current), version_key(manifest["version"])
            if old > new or (old == new and current != manifest["version"]):
                raise ValueError(
                    "Refusing to replace a newer or conflicting dev publication"
                )
    with signing_keyring(require("S3_PUBLIC_URL"), require("GPG_KEY_ID")) as keyring:
        publish(storage, directory, manifest, keyring)
    promote(storage, channel, manifest, raw_manifest)


def changelog_notes(changelog, section):
    """Return a changelog section as Markdown, without its title."""
    lines = []
    inside = False
    for line in changelog.splitlines():
        if not inside:
            inside = line.startswith(f"`{section}`_")
            continue
        if re.match(r"`.*`_", line) or line.startswith(".. _"):
            break
        if re.fullmatch(r"-+", line):
            continue
        if re.fullmatch(r"~+", line):
            if lines:
                lines[-1] = "### " + lines[-1]
            continue
        lines.append(line)
    return "\n".join(lines).replace("``", "`").strip()


def gh(*args, cwd=None):
    return subprocess.run(
        ["gh", *args], check=True, cwd=cwd, stdout=subprocess.PIPE, text=True
    ).stdout


def gh_json(*args):
    """Return gh's JSON output, or None when the queried object does not exist."""
    result = subprocess.run(["gh", *args], capture_output=True, text=True, check=False)
    return json.loads(result.stdout) if result.returncode == 0 else None


def release_notes(repo, tag, changes):
    generated = gh(
        "api",
        "--method",
        "POST",
        f"repos/{repo}/releases/generate-notes",
        "-f",
        f"tag_name={tag}",
        "--jq",
        ".body",
    )
    commits = next(
        (
            line
            for line in generated.splitlines()
            if line.startswith("**Full Changelog**")
        ),
        "",
    )
    return "\n\n".join(part for part in (changes, commits) if part)


def verify_published(directory, tag):
    with tempfile.TemporaryDirectory(prefix="mirum-release-") as published:
        patterns = [arg for name in SIGNED for arg in ("--pattern", name)]
        gh("release", "download", tag, "--dir", published, *patterns)
        for name in SIGNED:
            if (Path(published) / name).read_bytes() != (directory / name).read_bytes():
                raise ValueError(f"Published release {tag} differs: {name}")


def publish_github(directory, manifest, channel, tag, changelog):
    repo, commit = require("GH_REPO"), require("GITHUB_SHA")
    version = manifest["version"]
    if not (directory / "manifest.json.asc").stat().st_size:
        raise ValueError("Missing manifest.json.asc")
    files = [*artifact_names(manifest), *SIGNED]
    mirror = (
        f"{require('S3_PUBLIC_URL').rstrip('/')}/{manifest['product']}/builds/{version}"
    )
    link = f"**Public mirror:** [Build manifest]({mirror}/manifest.json)"

    if channel == "dev":
        if gh_json("api", f"repos/{repo}/git/ref/tags/{tag}") is not None:
            gh(
                "api",
                "--method",
                "PATCH",
                f"repos/{repo}/git/refs/tags/{tag}",
                "-f",
                f"sha={commit}",
                "-F",
                "force=true",
            )
        else:
            gh(
                "api",
                "--method",
                "POST",
                f"repos/{repo}/git/refs",
                "-f",
                f"ref=refs/tags/{tag}",
                "-f",
                f"sha={commit}",
            )
        changes = release_notes(
            repo, tag, changelog_notes(changelog, "Unreleased") if changelog else ""
        )
        summary = f"Development build {version} from commit {commit}."
        body = "\n\n".join(part for part in (summary, changes, link) if part)
        action = (
            "edit" if gh_json("release", "view", tag, "--json", "isDraft") else "create"
        )
        options = ["--verify-tag"] if action == "create" else []
        gh(
            "release",
            action,
            tag,
            *options,
            "--title",
            tag,
            "--notes",
            body,
            "--prerelease",
            "--latest=false",
        )
    else:
        changes = changelog_notes(changelog, version) if changelog else ""
        if changelog and not changes:
            raise ValueError(f"docs/changelog.rst has no notes under {version}")
        body = f"{release_notes(repo, tag, changes)}\n\n{link}"
        existing = gh_json("release", "view", tag, "--json", "isDraft")
        if existing is not None and not existing["isDraft"]:
            # Never overwrite a published stable release; a retry only confirms
            # that it holds the same build.
            verify_published(directory, tag)
            print(f"GitHub release {tag} is already published")
            return
        if existing is None:
            gh(
                "release",
                "create",
                tag,
                "--verify-tag",
                "--draft",
                "--title",
                version if changelog else tag,
                *([] if changelog else ["--latest=false"]),
                "--notes",
                body,
            )

    gh("release", "upload", tag, *files, "--clobber", cwd=directory)
    if channel == "dev":
        assets = gh_json("release", "view", tag, "--json", "assets")["assets"]
        for asset in assets:
            if asset["name"] not in files:
                gh("release", "delete-asset", tag, asset["name"], "--yes")
    else:
        gh("release", "edit", tag, "--draft=false", "--notes", body)
    print(f"GitHub release {tag}: {version}")


def publish_galaxy(directory, manifest, channel):
    if channel != "stable":
        raise ValueError("Only stable releases are published to Ansible Galaxy")
    token = require("ANSIBLE_GALAXY_TOKEN")
    name = f"mirum-collection-{manifest['version']}.tar.gz"
    artifact = next((a for a in manifest["artifacts"] if a["filename"] == name), None)
    collection = directory / name
    data = collection.read_bytes()
    if artifact is None or digest(data) != artifact["sha256"]:
        raise ValueError(f"Ansible collection does not match manifest: {name}")
    files = runfiles.Create()
    env = {
        **os.environ,
        **files.EnvVars(),
        "ANSIBLE_GALAXY_SERVER_LIST": "galaxy",
        "ANSIBLE_GALAXY_SERVER_GALAXY_URL": GALAXY_URL,
        "ANSIBLE_GALAXY_SERVER_GALAXY_TOKEN": token,
    }
    env.pop("ANSIBLE_GALAXY_TOKEN")
    # Galaxy derives the namespace and collection name from the upload filename.
    with tempfile.TemporaryDirectory(prefix="mirum-galaxy-") as tmp:
        upload = Path(tmp) / f"dimidiumlabs-mirum-{manifest['version']}.tar.gz"
        upload.write_bytes(data)
        subprocess.run(
            [
                files.Rlocation("_main/ansible/galaxy"),
                "collection",
                "publish",
                str(upload),
                "--server",
                "galaxy",
            ],
            check=True,
            env=env,
        )


def main():
    parser = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    parser.add_argument("--input", type=Path, default=Path("dist/release"))
    parser.add_argument("command", choices=("s3", "github", "galaxy"))
    args = parser.parse_args()
    directory = args.input.resolve()
    raw_manifest = (directory / "manifest.json").read_bytes()
    manifest = parse_manifest(raw_manifest)
    channel, tag = release_ref(manifest["version"], os.environ.get("GITHUB_REF", ""))
    if args.command == "s3":
        # Check the GitHub release notes before advancing the stable channel.
        if channel == "stable" and manifest["product"] == "mirum":
            version = manifest["version"]
            if not changelog_notes(Path("docs/changelog.rst").read_text(), version):
                raise ValueError(f"docs/changelog.rst has no notes under {version}")
        publish_s3(directory, manifest, raw_manifest, channel)
    elif args.command == "github":
        changelog = (
            Path("docs/changelog.rst").read_text()
            if manifest["product"] == "mirum"
            else None
        )
        publish_github(directory, manifest, channel, tag, changelog)
    else:
        if manifest["product"] != "mirum":
            raise ValueError("Only Mirum publishes an Ansible collection")
        publish_galaxy(directory, manifest, channel)


if __name__ == "__main__":
    try:
        main()
    except (
        ValueError,
        KeyError,
        BotoCoreError,
        ClientError,
        OSError,
        subprocess.CalledProcessError,
    ) as error:
        print(f"publish: {error}", file=sys.stderr)
        sys.exit(1)
