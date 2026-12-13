# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

import json
import os
from pathlib import Path
import re
import shlex
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest


import manifest
import bundle

WINDOWS_ARCHIVE = Path(sys.argv.pop(1))
COMPONENT_ARCHIVE = Path(sys.argv.pop(1))
BUNDLE_DIRECTORY = Path(sys.argv.pop(1))
FIXTURES = {}
HOOKS = {"preinstall.sh", "postinstall.sh", "preremove.sh", "postremove.sh"}


class ScriptsTest(unittest.TestCase):
    def read_archive(self, path):
        with tarfile.open(path) as archive:
            files = {
                member.name.removeprefix("./"): member
                for member in archive
                if member.isfile()
            }
            data = archive.extractfile(files["manifest.json"]).read()
        return files, json.loads(data)

    def assert_header(self, document):
        self.assertEqual(
            list(document)[:9],
            [
                "schemaVersion",
                "product",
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
        self.assertTrue(document["version"])
        self.assertTrue(document["commit"])

    def test_native_windows_archive(self):
        files, document = self.read_archive(WINDOWS_ARCHIVE)
        self.assertEqual(set(files), {"fixture.exe", "manifest.json"})
        self.assert_header(document)
        self.assertEqual(
            {key: document[key] for key in ("kind", "name", "os", "arch", "abi")},
            {
                "kind": "engine",
                "name": "engine",
                "os": "windows",
                "arch": "amd64",
                "abi": "any",
            },
        )
        self.assertEqual(len(document), 9)

    def test_component_archive(self):
        files, document = self.read_archive(COMPONENT_ARCHIVE)
        self.assert_header(document)
        executable = "fixture-queue" + (".exe" if document["os"] == "windows" else "")
        self.assertEqual(
            set(files), {"manifest.json", "LICENSE", "queue/fixture-queue"}
        )
        self.assertEqual(document["kind"], "driver")
        self.assertEqual(document["name"], "fixture")
        self.assertEqual(document["abi"], "any")
        self.assertEqual(
            document["queue"], {"command": [f"queue/{executable}", "--flag"]}
        )
        self.assertEqual(files["queue/fixture-queue"].mode & 0o777, 0o755)
        self.assertEqual(files["manifest.json"].mode & 0o777, 0o644)

    def test_manifest_validation(self):
        template = {
            "kind": "monitor",
            "name": "monitor",
            "os": "darwin",
            "arch": "arm64",
            "abi": "any",
            "parts": {"monitor": ["monitor/mirum-monitor"]},
        }
        status = {"STABLE_MIRUM_VERSION": "1.2.3", "STABLE_MIRUM_COMMIT": "abc"}
        document = manifest.render(template, status)
        self.assertEqual(document["version"], "1.2.3")
        self.assertEqual(document["monitor"], {"command": ["monitor/mirum-monitor"]})
        for key, value, error in (
            ("abi", "gnu", "ABI"),
            ("kind", "worker", "kind"),
            ("os", "freebsd", "platform"),
            ("parts", {"kind": ["x"]}, "part"),
            ("parts", {"monitor": []}, "part"),
        ):
            with self.subTest(key=key, value=value):
                with self.assertRaisesRegex(ValueError, error):
                    manifest.render({**template, key: value}, status)
        with self.assertRaisesRegex(ValueError, "STABLE_MIRUM_VERSION"):
            manifest.render(template, {})

    def test_bundle_directory(self):
        _files, document = self.read_archive(COMPONENT_ARCHIVE)
        version, os_name, arch = document["version"], document["os"], document["arch"]
        archive = f"mirum-driver-fixture-{os_name}-{arch}-any-{version}.tar.gz"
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
            _files, document = self.read_archive(COMPONENT_ARCHIVE)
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
                        )
            with self.assertRaisesRegex(ValueError, "Duplicate"):
                bundle.collect(
                    [COMPONENT_ARCHIVE, COMPONENT_ARCHIVE],
                    version,
                    document["os"],
                    document["arch"],
                    directory / "duplicate",
                    document["commit"],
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
                )

    def test_platform_selection_and_substitutions(self):
        self.assertEqual(
            set(FIXTURES),
            {"linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64"},
        )
        for target, scripts in FIXTURES.items():
            system, arch = target.split("-")
            prefix = "/opt/fixture's prefix" if arch == "amd64" else ""
            config_dir = (
                prefix + "/etc/fixture" if system == "darwin" else "/etc/fixture"
            )
            privileged = arch == "amd64"
            paths = {
                "config_dir": config_dir,
                "config": config_dir + "/fixture.json",
                "state_dir": prefix + "/var/fixture"
                if system == "darwin"
                else "/var/lib/fixture",
                "log_dir": "/Library/Logs/fixture"
                if system == "darwin"
                else "/var/log/fixture",
            }
            paths["home"] = (
                ("/Users/fixture" if system == "darwin" else "/home/fixture")
                if privileged
                else paths["state_dir"]
            )
            self.assertEqual(
                set(scripts), HOOKS if system == "linux" else HOOKS - {"postremove.sh"}
            )
            for name, path in scripts.items():
                with self.subTest(target=target, hook=name):
                    text = path.read_text(encoding="utf-8")
                    self.assertEqual(path.parent.name, "scripts")
                    self.assertIn(f"# Target: {arch}-{system}", text)
                    self.assertNotRegex(text, r"@[A-Z_]+@")
                    self.assertNotIn("uname", text)
                    self.assertNotIn("arch()", text)
                    self.assertNotIn("common.sh", text)
                    self.assertNotIn("select_init", text)
                    self.assertNotRegex(
                        text, r"(?m)^(?:config|config_dir|state_dir|log_dir)="
                    )
                    self.assertNotRegex(
                        text, r"\$(?:\{)?(?:config|config_dir|state_dir|log_dir)\b"
                    )
                    if name == "preinstall.sh":
                        self.assertNotIn("usermod", text)
                        directories = {
                            shlex.split(line)[-1]
                            for line in text.splitlines()
                            if line.startswith("install -d ")
                        }
                        self.assertEqual(
                            directories,
                            {
                                paths["config_dir"],
                                paths["config_dir"] + "/secrets",
                                paths["home"],
                                paths["state_dir"],
                                paths["log_dir"],
                            },
                        )
                        commands = {
                            shlex.split(line)[-1]: shlex.split(line)
                            for line in text.splitlines()
                            if line.startswith("install -d ")
                        }
                        for directory in ("state_dir", "log_dir", "home"):
                            command = commands[paths[directory]]
                            owner = (
                                "root"
                                if privileged and directory != "home"
                                else "fixture"
                            )
                            group = (
                                "0" if privileged and directory != "home" else "fixture"
                            )
                            self.assertEqual(command[command.index("-o") + 1], owner)
                            self.assertEqual(command[command.index("-g") + 1], group)
                    elif name == "postinstall.sh":
                        condition = re.search(
                            r"^if \[ -f (.*) \]; then$", text, re.MULTILINE
                        )
                        self.assertIsNotNone(condition)
                        self.assertEqual(
                            shlex.split(condition.group(1)), [paths["config"]]
                        )
                    forbidden = (
                        ("dscl", "launchctl")
                        if system == "linux"
                        else ("systemctl", "rc-service", "getent", "useradd")
                    )
                    for command in forbidden:
                        self.assertNotIn(command, text)
                    if os.name != "nt":
                        self.assertTrue(path.stat().st_mode & 0o111)

    @unittest.skipIf(shutil.which("sh") is None, "POSIX shell is unavailable")
    def test_shell_syntax(self):
        for target, scripts in FIXTURES.items():
            for name, path in scripts.items():
                with self.subTest(target=target, hook=name):
                    result = subprocess.run(
                        [shutil.which("sh"), "-n", str(path)],
                        capture_output=True,
                        text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stderr)

    @unittest.skipIf(shutil.which("sh") is None, "POSIX shell is unavailable")
    def test_unknown_init_skips_integration(self):
        shell = shutil.which("sh")
        with tempfile.TemporaryDirectory() as empty_path:
            for target, scripts in FIXTURES.items():
                if not target.startswith("linux-"):
                    continue
                text = scripts["preremove.sh"].read_text(encoding="utf-8")
                with self.subTest(target=target):
                    # Mock only the root check. An empty PATH prevents init
                    # detection and any real service-manager invocation.
                    result = subprocess.run(
                        [shell],
                        input="id() { printf '0\\n'; }\n" + text,
                        env={**os.environ, "PATH": empty_path},
                        capture_output=True,
                        text=True,
                    )
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertIn("skipping service integration", result.stderr)


if __name__ == "__main__":
    for argument in sys.argv[1:]:
        if "=" in argument:
            target, argument = argument.split("=", 1)
            FIXTURES[target] = {}
        for path in argument.split():
            FIXTURES[target][Path(path).name] = Path(path)
    unittest.main(argv=[sys.argv[0]])
