# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

import hashlib
import importlib.util
import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path

import yaml
from package import PLATFORMS, package_collection, release_manifest

SOURCE = Path(sys.argv.pop(1)).resolve().parent
WINDOWS = Path(sys.argv.pop(1)).resolve()
MIRUM_DAEMON = Path(sys.argv.pop(1)).resolve()
VERSION = "0.4.0-dev.12+abc01"
ARTIFACT_SOURCE = "https://artifacts.example.test"
CONFIG = yaml.safe_load("""
instanceId: check
spaces: [{id: build, type: host, user: mirum_missing_7f4e3d}]
slots: [{id: workers, space: build, type: pgroup}]
forges:
  - id: github
    slot: workers
    type: github
    url: https://github.com/org/repo
    pat: {type: inline, value: must-not-leak}
""")


def filter_plugin(name):
    spec = importlib.util.spec_from_file_location(
        name, SOURCE / f"plugins/filter/{name}.py"
    )
    plugin = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(plugin)
    return plugin


class CollectionTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        # A mirror root with the published layout.
        self.artifacts = self.root / "artifacts"
        self.builds = self.artifacts / "mirum/builds" / VERSION
        self.builds.mkdir(parents=True)
        self.components = []
        for platform in PLATFORMS:
            os_name, arch = platform.split("-")
            abi = "gnu" if os_name == "linux" else "any"
            for kind, name, component_abi in (
                ("engine", "engine", "any"),
                ("monitor", "monitor", "any"),
                ("driver", "github", abi),
            ):
                self.write_component(
                    kind=kind, name=name, os=os_name, arch=arch, abi=component_abi
                )
        self.components.sort(key=lambda item: item["filename"])
        self.manifest = self.root / "manifest.json"
        self.write_manifest()
        self.env = dict(
            os.environ,
            PYTHONPATH=os.pathsep.join(sys.path),
            ANSIBLE_HOME=str(self.root / "home"),
            ANSIBLE_REMOTE_TEMP=str(self.root / "remote-tmp"),
            ANSIBLE_LOCAL_TEMP=str(self.root / "tmp"),
            ANSIBLE_COLLECTIONS_PATH=str(self.root / "collections"),
            ANSIBLE_NOCOLOR="1",
        )
        tasks = yaml.safe_load((SOURCE / "roles/config/tasks/unix.yml").read_text())
        self.configure = next(
            t["block"] for t in tasks if t["name"] == "Configure mirum"
        )

    def write_component(self, **identity):
        document = {
            "schemaVersion": 1,
            "product": "mirum",
            "version": VERSION,
            "commit": "0" * 40,
            **identity,
        }
        kind, name = identity["kind"], identity["name"]
        slug = kind if name == kind else f"{kind}-{name}"
        prefix = "mirum" if kind == "engine" else f"mirum-{slug}"
        path = self.builds / (
            f"{prefix}-{identity['os']}-{identity['arch']}-"
            f"{identity['abi']}-{VERSION}.tar.gz"
        )
        content = json.dumps(document).encode()
        with tarfile.open(path, "w:gz") as archive:
            member = tarfile.TarInfo("./manifest.json")
            member.size = len(content)
            archive.addfile(member, io.BytesIO(content))
        data = path.read_bytes()
        self.components.append(
            {
                "filename": path.name,
                "sha256": hashlib.sha256(data).hexdigest(),
                "size": len(data),
                **identity,
            }
        )

    def write_manifest(self, **fields):
        self.manifest.write_text(
            json.dumps(
                {
                    "schemaVersion": 2,
                    "product": "mirum",
                    "version": VERSION,
                    "commit": "0" * 40,
                    "artifacts": self.components,
                    **fields,
                }
            )
        )

    def cli(self, module, *args, expected=0):
        result = subprocess.run(
            [sys.executable, "-m", module, *map(str, args)],
            env=self.env,
            text=True,
            capture_output=True,
            timeout=60,
        )
        output = result.stdout + result.stderr
        self.assertEqual(result.returncode, expected, output)
        return output

    def play(self, body, variables=None, *args, expected=0):
        path = self.root / "play.yml"
        path.write_text(
            yaml.safe_dump([{"hosts": "localhost", "gather_facts": False, **body}])
        )
        variables = {"ansible_python_interpreter": sys.executable, **(variables or {})}
        return self.cli(
            "ansible.cli.playbook",
            "-i",
            "localhost,",
            "-c",
            "local",
            "-e",
            json.dumps(variables),
            *args,
            path,
            expected=expected,
        )

    def source_collection(self):
        path = self.root / "collections/ansible_collections/dimidiumlabs/mirum"
        path.parent.mkdir(parents=True)
        path.symlink_to(SOURCE, target_is_directory=True)

    def install_collection(self):
        stub = self.root / "LICENSE"
        stub.write_text("test fixture")
        files = [
            p
            for directory in ("roles", "meta", "plugins", "vars")
            for p in (SOURCE / directory).rglob("*")
            if p.is_file()
        ] + [SOURCE / "README.md"]
        archive = package_collection(
            SOURCE,
            files,
            [self.manifest],
            ARTIFACT_SOURCE,
            stub,
            self.root / "collection",
        )
        for item in (archive, WINDOWS):
            self.cli(
                "ansible.cli.galaxy",
                "collection",
                "install",
                item,
                "--no-deps",
                "--offline",
                "-p",
                self.root / "collections",
            )
        return archive

    def test_manifest(self):
        expected = json.loads(self.manifest.read_bytes())
        other = self.root / "other.json"
        first, *rest = self.components
        other.write_text(json.dumps({**expected, "artifacts": [first]}))
        self.write_manifest(artifacts=rest)
        self.assertEqual(release_manifest([other, self.manifest]), expected)
        self.assertEqual(release_manifest([self.manifest, other]), expected)
        for changes, error in (
            ({"commit": "1" * 40}, "commit mismatch"),
            ({"version": "1.2.3"}, "Version"),
            ({"artifacts": [first]}, "Duplicate artifact filename"),
            (
                {"artifacts": [{**first, "filename": "other.tar.gz"}]},
                "Duplicate artifact identity",
            ),
        ):
            with self.subTest(error=error):
                self.write_manifest(**changes)
                with self.assertRaisesRegex(ValueError, error):
                    release_manifest([other, self.manifest])
        for fields, error in (
            ({"schemaVersion": 1}, "Unsupported release manifest"),
            ({"version": "../../unexpected"}, "semantic version"),
        ):
            with self.subTest(fields=fields):
                self.write_manifest(**fields)
                with self.assertRaisesRegex(ValueError, error):
                    release_manifest([self.manifest])
        self.write_manifest(
            artifacts=[
                component
                for component in self.components
                if (component["kind"], component["os"], component["arch"])
                != ("engine", "linux", "amd64")
            ]
        )
        with self.assertRaisesRegex(FileNotFoundError, "engine.*linux-amd64"):
            release_manifest([self.manifest])

    def test_package_requires_artifact_source(self):
        with self.assertRaisesRegex(ValueError, "Artifact source"):
            package_collection(
                SOURCE,
                [],
                [self.manifest],
                "",
                self.root / "LICENSE",
                self.root / "collection",
            )

    def test_windows_service_sid(self):
        # Windows derives virtual service account SIDs from the upper-case name.
        digest = hashlib.sha1("mirum".upper().encode("utf-16-le")).digest()
        expected = "S-1-5-80-" + "-".join(
            str(int.from_bytes(digest[offset : offset + 4], "little"))
            for offset in range(0, len(digest), 4)
        )
        variables = yaml.safe_load((SOURCE / "vars/windows.yml").read_text())
        self.assertEqual(variables["service_sid"], expected)

    def test_filters(self):
        plugin = filter_plugin("secret")
        source = {"type": "file", "value": "/etc/mirum/secrets/token"}
        results = {
            "token": {"state": "present", "source": source, "changed": True},
            "unused": {"state": "present", "changed": True},
        }
        explicit = {"type": "file", "value": "/external/token"}
        config = {"forges": [{"pat": {"secret": "token"}}, {"pat": explicit}]}
        plan = plugin.secret_plan(config, results)
        self.assertEqual(
            plan,
            {
                "config": {"forges": [{"pat": source}, {"pat": explicit}]},
                "changed": True,
            },
        )
        self.assertEqual(config["forges"][0]["pat"], {"secret": "token"})
        results["token"]["changed"] = False
        self.assertFalse(plugin.secret_plan(config, results)["changed"])
        for results in ({}, {"token": {"state": "absent"}}):
            with self.assertRaises(plugin.AnsibleFilterError):
                plugin.secret_plan(config, results)
        diagnostic = filter_plugin("config_check")
        for stdout in (
            None,
            "must-not-leak",
            '{"kind":"parse","message":"must-not-leak"}',
            '{"kind":"space_identity","message":["must-not-leak"]}',
        ):
            self.assertNotIn("must-not-leak", diagnostic.config_check_message(stdout))

    def test_collection(self):
        with tarfile.open(self.install_collection()) as collection:
            metadata = json.load(collection.extractfile("MANIFEST.json"))[
                "collection_info"
            ]
            self.assertEqual(metadata["namespace"], "dimidiumlabs")
            self.assertEqual(metadata["name"], "mirum")
            self.assertEqual(metadata["version"], VERSION)
            self.assertEqual(metadata["dependencies"], {"ansible.windows": ">=3.0.0"})
            self.assertEqual(metadata["license"], ["BSD-3-Clause", "MIT"])
            self.assertNotIn("galaxy.yml.tpl", collection.getnames())
            url = (
                f"https://dimidiumlabs.io/mirum/doc/{VERSION}/manual/installation.html"
            )
            self.assertEqual(metadata["documentation"], url)
            self.assertIn(
                url + "#ansible-collection",
                collection.extractfile("README.md").read().decode(),
            )
            self.assertEqual(
                json.load(collection.extractfile("roles/package/vars/release.yml")),
                {
                    "_mirum_service_release_version": VERSION,
                    "_mirum_service_release_source": ARTIFACT_SOURCE,
                    "_mirum_service_release_artifacts": self.components,
                },
            )
        # Static imports resolve modules in every OS branch without executing them.
        imports = [
            {
                "ansible.builtin.import_role": {
                    "name": f"dimidiumlabs.mirum.{role}",
                    "tasks_from": task.name,
                }
            }
            for role in ("package", "config", "secret", "identity")
            for task in sorted((SOURCE / "roles" / role / "tasks").glob("*.yml"))
        ]
        self.play({"tasks": imports}, None, "--syntax-check")

    def test_windows_install_decision(self):
        tasks = yaml.safe_load(
            (SOURCE / "roles/package/tasks/present_windows.yml").read_text()
        )
        decide = next(
            t for t in tasks if t["name"] == "Decide whether installation is required"
        )
        service = {
            "path": "mirum-daemon -config daemon.json",
            "username": r"NT SERVICE\mirum",
        }
        variables = {
            "_mirum_service_command": service["path"],
            "_mirum_service_release_version": VERSION,
            "_mirum_service_installed": {"rc": 0, "stdout": VERSION + "\r\n"},
            "_mirum_service_info": {"exists": True, "services": [service]},
            "_mirum_service_complete": {"stat": {"exists": True}},
        }
        cases = [
            ({}, False),
            ({"_mirum_service_info": {"exists": False, "services": []}}, True),
            ({"_mirum_service_complete": {"stat": {"exists": False}}}, True),
            ({"_mirum_service_installed": {"rc": 0, "stdout": "older release"}}, True),
            (
                {
                    "_mirum_service_info": {
                        "exists": True,
                        "services": [{**service, "username": "LocalSystem"}],
                    }
                },
                True,
            ),
        ]
        self.play(
            {
                "tasks": [
                    {
                        "vars": {**variables, **overrides},
                        "block": [
                            decide,
                            {
                                "ansible.builtin.assert": {
                                    "that": f"_mirum_service_install_needed == {str(expected).lower()}",
                                }
                            },
                        ],
                    }
                    for overrides, expected in cases
                ]
            }
        )

    def test_config_validation(self):
        self.source_collection()
        task = next(t for t in self.configure if t["name"] == "Write configuration")
        copy = task["block"][0]
        copy.pop("notify")
        for key in ("owner", "group"):
            copy["ansible.builtin.copy"].pop(key)
        config_dir = self.root / "config"
        config_dir.mkdir()
        dest = config_dir / "daemon.json"
        dest.write_text("working configuration")
        variables = {
            "_mirum_service_path": {
                "bin": str(MIRUM_DAEMON.parent),
                "config": str(config_dir),
            },
            "_mirum_service_config_defaults": {},
        }
        for config, message in (
            (
                {"instanceId": "host", "typo": "must-not-leak"},
                "Detailed output is hidden",
            ),
            (CONFIG, "mirum_missing_7f4e3d"),
        ):
            with self.subTest(message=message):
                variables["_mirum_service_secret_plan"] = {"config": config}
                output = self.play({"tasks": [task]}, variables, "--diff", expected=2)
                self.assertIn(message, output)
                self.assertNotIn("must-not-leak", output)
                self.assertEqual(dest.read_text(), "working configuration")
        variables["_mirum_service_secret_plan"] = {"config": {"instanceId": "host"}}
        self.play({"tasks": [task]}, variables)
        self.assertEqual(json.loads(dest.read_text()), {"instanceId": "host"})
        self.assertRegex(self.play({"tasks": [task]}, variables), r"\bchanged=0\b")

    def test_package_current_is_untouched(self):
        self.install_collection()
        root = self.root / "current"
        (root / "bin").mkdir(parents=True)
        (root / "state").mkdir()
        daemon = root / "bin/mirum-daemon"
        daemon.write_text(f"#!/bin/sh\nprintf '%s\\n' '{VERSION}'\n")
        daemon.chmod(0o755)
        # The CLI records its arguments and the files of a local mirror, and
        # reports components as current.
        calls = root / "calls"
        cli = root / "bin/mirum"
        cli.write_text(
            "#!/bin/sh\n"
            f"printf '%s\\n' \"$*\" >> '{calls}'\n"
            f"""for a; do [ ! -d "$a" ] || (cd "$a" && find . -type f | sort) >> '{calls}'; done\n"""
            """printf '{"changed": false, "components": []}\\n'\n"""
        )
        cli.chmod(0o755)
        (root / "state/.mirum-release").write_text(VERSION)
        (root / "service").write_text("existing service definition")
        variables = {
            "ansible_facts": {
                "system": "Linux",
                "os_family": "Debian",
                "architecture": "x86_64",
                "service_mgr": "systemd",
            },
            "_mirum_service_paths": {
                "linux": {
                    key: str(root / key)
                    for key in ("config", "state", "logs", "bin", "service")
                }
            },
            # Package must not resolve configuration or secret references.
            "mirum_config": None,
        }
        play = {"roles": ["dimidiumlabs.mirum.package"]}
        for args in ((), ("--check",)):
            output = self.play(play, variables, *args)
            self.assertRegex(output, r"\bchanged=0\b")
        self.assertEqual((root / "service").read_text(), "existing service definition")
        self.play(play, {**variables, "mirum_components": ["driver-github"]})
        install = (
            f"components install --json --os linux --arch amd64 "
            f"--archives {root}/state/archives --mirror {ARTIFACT_SOURCE} --abi gnu,any"
        )
        self.assertEqual(
            calls.read_text().splitlines(), [install, install + " driver-github"]
        )
        # A vendored mirror keeps the published layout on the host.
        for name in ("packages.gpg", f"mirum/builds/{VERSION}/manifest.json"):
            (self.artifacts / name).write_text("signed")
        (self.builds / "manifest.json.asc").write_text("signature")
        calls.unlink()
        self.play(play, {**variables, "mirum_artifact_source": str(self.artifacts)})
        call, *files = calls.read_text().splitlines()
        self.assertRegex(call, r"--mirror /\S+-mirum --abi gnu,any$")
        builds = f"./mirum/builds/{VERSION}/"
        self.assertEqual(
            files,
            [
                builds + name
                for name in (
                    "manifest.json",
                    "manifest.json.asc",
                    f"mirum-driver-github-linux-amd64-gnu-{VERSION}.tar.gz",
                    f"mirum-monitor-linux-amd64-any-{VERSION}.tar.gz",
                )
            ]
            + ["./packages.gpg"],
        )
        output = self.play(
            play, {**variables, "mirum_components": ["driver-forgejo"]}, expected=2
        )
        self.assertIn("requested components for this platform: driver-forgejo", output)

    def test_config_requires_package_and_explicit_state(self):
        self.install_collection()
        variables = {
            "ansible_facts": {
                "system": "Linux",
                "os_family": "Debian",
                "architecture": "x86_64",
                "service_mgr": "systemd",
            },
            "_mirum_service_paths": {
                "linux": {
                    key: str(self.root / key)
                    for key in ("config", "state", "logs", "bin", "service")
                }
            },
        }
        play = {"roles": ["dimidiumlabs.mirum.config"]}
        output = self.play(play, variables, expected=2)
        self.assertIn("Run dimidiumlabs.mirum.package successfully", output)
        output = self.play(play, variables, "--check")
        self.assertIn("Would configure Mirum after package installation", output)
        for state in ("present", "absent"):
            output = self.play(
                play, {**variables, "mirum_config_state": state}, expected=2
            )
            self.assertIn("mirum_config_state started or stopped", output)

    def test_package_never_schedules_restart(self):
        for path in (SOURCE / "roles/package/tasks").glob("*.yml"):
            tasks = path.read_text()
            self.assertNotIn("notify:", tasks)
            self.assertNotIn("flush_handlers", tasks)
        tasks = yaml.safe_load(
            (SOURCE / "roles/package/tasks/present_windows.yml").read_text()
        )
        install = next(
            t["block"] for t in tasks if t["name"] == "Install pinned release"
        )
        register = next(
            t["ansible.windows.win_service"]
            for t in install
            if t["name"] == "Register native service without startup or recovery"
        )
        self.assertEqual(register["start_mode"], "disabled")
        self.assertEqual(register["failure_actions"], [])

    def test_package_lifecycle(self):
        self.install_collection()
        root = self.root / "check"
        variables = {
            "ansible_facts": {
                "system": "Linux",
                "os_family": "Debian",
                "architecture": "x86_64",
                "service_mgr": "systemd",
                "pkg_mgr": "apt",
                "distribution": "Debian",
                "distribution_major_version": "12",
            },
            # Validate the real package selection without managing host packages.
            "_mirum_service_packages": [],
            "_mirum_service_paths": {
                "linux": {
                    key: str(root / key)
                    for key in ("config", "state", "logs", "bin", "service")
                }
            },
            "mirum_config": CONFIG,
            "mirum_artifact_source": str(self.artifacts),
        }
        play = {"roles": ["dimidiumlabs.mirum.package"]}
        output = self.play(play, variables, "--check", "--diff")
        self.assertNotIn("must-not-leak", output)
        self.assertFalse(root.exists())
        # A bad archive must never be extracted or installed.
        with (self.builds / f"mirum-linux-amd64-any-{VERSION}.tar.gz").open(
            "ab"
        ) as stream:
            stream.write(b"tampered")
        output = self.play(play, variables, expected=2)
        self.assertIn("mirum archive SHA-256 mismatch", output)
        self.assertNotIn("must-not-leak", output)
        self.assertFalse(root.exists())
        # Exercise file cleanup without invoking the host's service manager.
        variables["ansible_facts"].pop("service_mgr")
        variables.update(
            mirum_package_state="absent",
            mirum_config=None,
            mirum_artifact_source="unused",
        )
        names = {"mirum", "mirum-daemon"}
        files = {f"bin/{name}": name for name in names | {"custom"}}
        files.update(
            {
                "state/.mirum-release": VERSION,
                "service": "unmanaged service",
                "config/daemon.json": "{}",
                "config/components.json": "{}",
                "config/secrets/token": "retained credential",
            }
        )
        for name, contents in files.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(contents)
        self.play(play, variables, "--check")
        self.assertTrue((root / "bin/mirum-daemon").exists())
        self.assertTrue((root / "state").exists())
        self.play(play, variables)
        self.assertEqual({p.name for p in (root / "bin").iterdir()}, {"custom"})
        self.assertEqual((root / "service").read_text(), "unmanaged service")
        for name in (
            "state/.mirum-release",
            "config/daemon.json",
            "config/components.json",
        ):
            self.assertTrue((root / name).exists())
        self.assertRegex(self.play(play, variables), r"\bchanged=0\b")
        variables["mirum_remove_data"] = True
        self.play(play, variables)
        self.assertEqual({p.name for p in (root / "config").iterdir()}, {"secrets"})
        self.assertFalse((root / "state").exists())
        self.assertEqual(
            (root / "config/secrets/token").read_text(), "retained credential"
        )


if __name__ == "__main__":
    unittest.main()
