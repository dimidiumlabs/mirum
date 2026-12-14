# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

import json
from pathlib import Path
import sys
import tarfile
import tempfile
import unittest

import manifest
import bundle

ENGINE_ARCHIVE = Path(sys.argv.pop(1))
COMPONENT_ARCHIVE = Path(sys.argv.pop(1))
BUNDLE_DIRECTORY = Path(sys.argv.pop(1))


class ComponentTest(unittest.TestCase):
    def read_archive(self, path):
        with tarfile.open(path) as archive:
            files = {
                member.name.removeprefix("./"): member
                for member in archive
                if member.isfile()
            }
            data = archive.extractfile(files["manifest.json"]).read()
            document = json.loads(data)
            parts = {}
            for part in document["parts"]:
                member = files[part + ".tar"]
                self.assertEqual(member.mode & 0o777, 0o644)
                with tarfile.open(
                    fileobj=archive.extractfile(member), mode="r:"
                ) as inner:
                    parts[part] = {
                        item.name.removeprefix("./"): item
                        for item in inner
                        if item.isfile()
                    }
        return files, parts, document

    def assert_header(self, document):
        self.assertEqual(
            list(document)[:10],
            [
                "schemaVersion",
                "product",
                "protocol",
                "version",
                "commit",
                "kind",
                "name",
                "os",
                "arch",
                "abi",
            ],
        )
        self.assertEqual(document["schemaVersion"], 1)
        self.assertEqual(document["product"], "mirum")
        self.assertEqual(document["protocol"], 1)
        self.assertTrue(document["version"])
        self.assertTrue(document["commit"])

    def test_engine_archive(self):
        files, parts, document = self.read_archive(ENGINE_ARCHIVE)
        self.assert_header(document)
        self.assertEqual(document["kind"], "engine")
        self.assertEqual(document["name"], "engine")
        executable = "fixture.exe" if document["os"] == "windows" else "fixture"
        self.assertEqual(set(files), {"manifest.json", "cli.tar", "daemon.tar"})
        self.assertEqual(set(parts["cli"]), {executable})
        self.assertEqual(set(parts["daemon"]), {executable, "daemon.json"})
        for part in ("cli", "daemon"):
            self.assertEqual(document["parts"][part], {"command": [executable]})
            self.assertEqual(parts[part][executable].mode & 0o777, 0o755)

    def test_component_archive(self):
        files, parts, document = self.read_archive(COMPONENT_ARCHIVE)
        self.assert_header(document)
        executable = "fixture-queue" + (".exe" if document["os"] == "windows" else "")
        self.assertEqual(set(files), {"manifest.json", "LICENSE", "queue.tar"})
        self.assertEqual(set(parts["queue"]), {executable})
        self.assertEqual(document["kind"], "driver")
        self.assertEqual(document["name"], "nope")
        self.assertEqual(document["abi"], "any")
        self.assertEqual(
            document["parts"]["queue"], {"command": [executable, "--flag"]}
        )
        self.assertEqual(parts["queue"][executable].mode & 0o777, 0o755)
        self.assertEqual(files["manifest.json"].mode & 0o777, 0o644)

    def test_manifest_validation(self):
        template = {
            "product": "acme",
            "kind": "monitor",
            "name": "monitor",
            "os": "darwin",
            "arch": "arm64",
            "abi": "any",
            "parts": {"monitor": ["mirum-monitor"]},
        }
        status = {"STABLE_MIRUM_VERSION": "1.2.3", "STABLE_MIRUM_COMMIT": "abc"}
        document = manifest.render(template, status)
        self.assertEqual(document["version"], "1.2.3")
        self.assertEqual(document["product"], "acme")
        self.assertEqual(document["parts"]["monitor"], {"command": ["mirum-monitor"]})
        for key, value, error in (
            ("abi", "gnu", "ABI"),
            ("kind", "worker", "kind"),
            ("os", "freebsd", "platform"),
            ("parts", {"": ["x"]}, "part"),
            ("parts", {"monitor": []}, "part"),
        ):
            with self.subTest(key=key, value=value):
                with self.assertRaisesRegex(ValueError, error):
                    manifest.render({**template, key: value}, status)
        with self.assertRaisesRegex(ValueError, "STABLE_MIRUM_VERSION"):
            manifest.render(template, {})

    def test_bundle_directory(self):
        _files, _parts, document = self.read_archive(COMPONENT_ARCHIVE)
        version, os_name, arch = document["version"], document["os"], document["arch"]
        archive = f"fixture-{os_name}-{arch}-any-{version}.tar.gz"
        metadata = f"manifest-{os_name}-{arch}.json"
        self.assertEqual(
            {path.name for path in BUNDLE_DIRECTORY.iterdir()},
            {archive, metadata},
        )
        self.assertEqual(
            (BUNDLE_DIRECTORY / archive).read_bytes(), COMPONENT_ARCHIVE.read_bytes()
        )
        self.assertEqual(
            json.loads((BUNDLE_DIRECTORY / metadata).read_bytes()),
            {
                "schemaVersion": 2,
                "product": "mirum",
                "protocol": 1,
                "version": version,
                "commit": document["commit"],
                "artifacts": [
                    bundle.describe(
                        BUNDLE_DIRECTORY / archive,
                        {k: document[k] for k in ("kind", "name", "os", "arch", "abi")},
                    )
                ],
            },
        )

    def test_bundle_validation(self):
        with tempfile.TemporaryDirectory() as directory:
            directory = Path(directory)
            _files, parts, document = self.read_archive(COMPONENT_ARCHIVE)
            version = document["version"]
            for name, args, error in (
                ("version", ("0.0.0", "linux", "amd64"), "Version mismatch"),
                ("platform", (version, "plan9", "amd64"), "Platform mismatch"),
            ):
                with self.subTest(name):
                    with self.assertRaisesRegex(ValueError, error):
                        bundle.collect(
                            [COMPONENT_ARCHIVE],
                            *args,
                            directory / name,
                            document["commit"],
                            document["product"],
                        )
            with self.assertRaisesRegex(ValueError, "Duplicate"):
                bundle.collect(
                    [COMPONENT_ARCHIVE] * 2,
                    version,
                    document["os"],
                    document["arch"],
                    directory / "duplicate",
                    document["commit"],
                    document["product"],
                )
            empty = directory / "empty.tar.gz"
            with tarfile.open(empty, "w:gz"):
                pass
            with self.assertRaisesRegex(ValueError, "Missing manifest.json"):
                bundle.collect(
                    [empty],
                    version,
                    "linux",
                    "amd64",
                    directory / "e",
                    document["commit"],
                    document["product"],
                )


if __name__ == "__main__":
    unittest.main()
