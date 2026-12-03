# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

import hashlib
import importlib.util
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
import unittest

import yaml
from build_collection import build_collection
from release_manifest import PLATFORMS, release_manifest, write_manifest

SOURCE = Path(sys.argv.pop(1)).resolve().parent
WINDOWS = Path(sys.argv.pop(1)).resolve()
MIRUM_DAEMON = Path(sys.argv.pop(1)).resolve()
VERSION = "0.4.0-dev.12+abc01"
ARTIFACT_SOURCE = "https://artifacts.example.test/release"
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
        self.artifacts = self.root / "artifacts"
        self.artifacts.mkdir()
        (self.artifacts / "VERSION").write_text(VERSION)
        for platform in PLATFORMS:
            os_name, arch = platform.split("-")
            content = f"{arch}-{os_name}".encode()
            with tarfile.open(
                self.artifacts / f"mirum-{arch}-{os_name}-{VERSION}.tar.gz", "w:gz"
            ) as archive:
                member = tarfile.TarInfo("./TARGET")
                member.size = len(content)
                archive.addfile(member, io.BytesIO(content))
        self.env = dict(
            os.environ,
            PYTHONPATH=os.pathsep.join(sys.path),
            ANSIBLE_HOME=str(self.root / "home"),
            ANSIBLE_REMOTE_TEMP=str(self.root / "remote-tmp"),
            ANSIBLE_LOCAL_TEMP=str(self.root / "tmp"),
            ANSIBLE_COLLECTIONS_PATH=str(self.root / "collections"),
            ANSIBLE_NOCOLOR="1",
        )
        tasks = yaml.safe_load(
            (SOURCE / "roles/service/tasks/present_unix.yml").read_text()
        )
        self.configure = next(
            t["block"] for t in tasks if t["name"] == "Configure mirum"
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
        release = self.root / "release.yml"
        write_manifest(self.artifacts, release)
        stub = self.root / "LICENSE"
        stub.write_text("test fixture")
        files = {
            p.relative_to(SOURCE).as_posix(): str(p)
            for directory in ("roles", "meta", "plugins", "vars")
            for p in (SOURCE / directory).rglob("*")
            if p.is_file()
        }
        archive = build_collection(
            {
                "files": {**files, "LICENSE": str(stub)},
                "templates": {
                    "README.md": str(SOURCE / "README.md"),
                    "galaxy.yml": str(SOURCE / "galaxy.yml.tpl"),
                    "roles/service/vars/release.yml": str(release),
                },
                "substitutions": {
                    "@VERSION@": VERSION,
                    "@ARTIFACT_SOURCE@": ARTIFACT_SOURCE,
                },
                "substitution_files": {},
                "stamp_substitutions": {},
                "validation": {},
            },
            self.root / "collection.tar.gz",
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
        version, manifest = release_manifest(self.artifacts)
        self.assertEqual(version, VERSION)
        self.assertEqual(set(manifest), set(PLATFORMS))
        for platform, artifact in manifest.items():
            os_name, arch = platform.split("-")
            self.assertEqual(
                artifact["filename"], f"mirum-{arch}-{os_name}-{VERSION}.tar.gz"
            )
            self.assertEqual(
                artifact["sha256"],
                hashlib.sha256(
                    (self.artifacts / artifact["filename"]).read_bytes()
                ).hexdigest(),
            )
        next(self.artifacts.glob("*.tar.gz")).unlink()
        with self.assertRaises(FileNotFoundError):
            release_manifest(self.artifacts)
        (self.artifacts / "VERSION").write_text("../../unexpected")
        with self.assertRaisesRegex(ValueError, "semantic version"):
            release_manifest(self.artifacts)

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
            url = (
                f"https://dimidiumlabs.io/mirum/doc/{VERSION}/manual/installation.html"
            )
            self.assertEqual(metadata["documentation"], url)
            self.assertIn(
                url + "#ansible-collection",
                collection.extractfile("README.md").read().decode(),
            )
            self.assertEqual(
                json.load(collection.extractfile("roles/service/vars/release.yml")),
                {
                    "_mirum_service_release_version": VERSION,
                    "_mirum_service_release_source": ARTIFACT_SOURCE,
                    "_mirum_service_release_artifacts": release_manifest(
                        self.artifacts
                    )[1],
                },
            )
            tasks = yaml.safe_load(
                collection.extractfile("roles/service/tasks/present_windows.yml").read()
            )
            install = next(
                t["block"] for t in tasks if t["name"] == "Install pinned release"
            )
            by_name = {t["name"]: t for t in install}
            order = [
                "Disable automatic startup and recovery before stopping the service",
                "Wait for installation processes and file locks to be released",
                "Invalidate completed installation before replacing files",
                "Install binaries",
                "Remove previous runtime",
                "Install runtime",
                "Register native service and configure recovery",
                "Mark completed runtime installation",
            ]
            indices = [list(by_name).index(name) for name in order]
            self.assertEqual(indices, sorted(indices))
            self.assertEqual(
                by_name[order[0]]["ansible.windows.win_service"],
                {
                    "name": "mirum",
                    "start_mode": "disabled",
                    "failure_actions": [],
                    "state": "stopped",
                },
            )
            self.assertEqual(
                by_name[order[2]]["ansible.windows.win_file"]["path"],
                r"{{ _mirum_service_path.runtime }}\.mirum-release",
            )
            gate = by_name[order[1]]["ansible.windows.win_powershell"]
            self.assertEqual(
                gate["parameters"],
                {
                    "Bin": "{{ _mirum_service_path.bin }}",
                    "Runtime": "{{ _mirum_service_path.runtime }}",
                },
            )
            self.assertIn(
                "Get-CimInstance Win32_Process -ErrorAction Stop", gate["script"]
            )
            self.assertIn("[System.IO.File]::Open", gate["script"])
            self.assertIn("finally", gate["script"])
            self.assertIn("$handle.Dispose()", gate["script"])
            service = next(
                t["ansible.windows.win_service"]
                for t in install
                if t["name"] == "Register native service and configure recovery"
            )
            self.assertEqual(service["username"], r"NT SERVICE\mirum")
            self.assertEqual(service["path"], "{{ _mirum_service_command }}")
            self.assertTrue(service["failure_actions_on_non_crash_failure"])
            self.assertEqual(service["pre_shutdown_timeout_ms"], 60000)
            self.assertEqual(
                service["failure_actions"], [{"type": "restart", "delay_ms": 10000}]
            )
        # Static imports resolve modules in every OS branch without executing them.
        imports = [
            {
                "ansible.builtin.import_role": {
                    "name": f"dimidiumlabs.mirum.{role}",
                    "tasks_from": task.name,
                }
            }
            for role in ("service", "secret", "identity")
            for task in sorted((SOURCE / "roles" / role / "tasks").glob("*.yml"))
        ]
        self.play({"tasks": imports}, None, "--syntax-check")

    def test_windows_install_decision(self):
        tasks = yaml.safe_load(
            (SOURCE / "roles/service/tasks/present_windows.yml").read_text()
        )
        decide = next(
            t for t in tasks if t["name"] == "Decide whether installation is required"
        )
        command = (
            r'"C:\Program Files\mirum\mirum-daemon.exe" '
            r'-config "C:\ProgramData\mirum\mirum.json"'
        )
        service = {"path": command, "username": r"NT SERVICE\mirum"}
        variables = {
            "_mirum_service_command": command,
            "_mirum_service_release_version": VERSION,
            "_mirum_service_installed": {"rc": 0, "stdout": VERSION + "\r\n"},
            "_mirum_service_info": {"exists": True, "services": [service]},
            "_mirum_service_runtime": {"stat": {"exists": True}},
        }
        cases = [
            ("Current installation", {}, False),
            (
                "Case-insensitive service identity and command",
                {
                    "_mirum_service_info": {
                        "exists": True,
                        "services": [
                            {"path": command.upper(), "username": r"nt service\Mirum"}
                        ],
                    }
                },
                False,
            ),
            (
                "Wrong service identity",
                {
                    "_mirum_service_info": {
                        "exists": True,
                        "services": [{**service, "username": "LocalSystem"}],
                    }
                },
                True,
            ),
            (
                "Missing service",
                {"_mirum_service_info": {"exists": False, "services": []}},
                True,
            ),
            (
                "Missing runtime marker",
                {"_mirum_service_runtime": {"stat": {"exists": False}}},
                True,
            ),
            (
                "Different release",
                {"_mirum_service_installed": {"rc": 0, "stdout": "older release"}},
                True,
            ),
            (
                "Missing executable",
                {"_mirum_service_installed": {}},
                True,
            ),
            ("Different command", {"_mirum_service_command": "other"}, True),
        ]
        self.play(
            {
                "tasks": [
                    {
                        "name": name,
                        "vars": {**variables, **overrides},
                        "block": [
                            decide,
                            {
                                "ansible.builtin.assert": {
                                    "that": f"_mirum_service_install_needed == {str(expected).lower()}"
                                }
                            },
                        ],
                    }
                    for name, overrides, expected in cases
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
        dest = config_dir / "mirum.json"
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

    def test_role_results(self):
        self.source_collection()
        play = yaml.safe_load("""
roles:
  - role: dimidiumlabs.mirum.identity
    vars: {mirum_identity_name: mirum-test-space}
  - role: dimidiumlabs.mirum.identity
    vars: {mirum_identity_name: mirum-test-retired, mirum_identity_state: absent}
  - role: dimidiumlabs.mirum.secret
    vars: {mirum_secret_name: test-key, mirum_secret_value: must-not-leak}
  - role: dimidiumlabs.mirum.secret
    vars: {mirum_secret_name: retired-key, mirum_secret_state: absent}
tasks:
  - ansible.builtin.assert:
      that:
        - "'value' not in mirum_secret_results['test-key']"
        - mirum_secret_results['test-key'].state == 'present'
        - mirum_secret_results['retired-key'].state == 'absent'
        - not mirum_secret_results['retired-key'].changed
  - ansible.builtin.set_fact:
      _mirum_service_secret_plan: "{{ {'pat': {'secret': 'test-key'}} | dimidiumlabs.mirum.secret_plan(mirum_secret_results) }}"
handlers:
  - name: Record managed secret changes
    listen: mirum service restart
    ansible.builtin.debug: {msg: managed secret changed}
""")
        # Older controllers do not reject append=true without groups themselves.
        identity = yaml.safe_load(
            (SOURCE / "roles/identity/tasks/unix.yml").read_text()
        )
        play["vars"] = {
            "_test_identity_append": next(
                t["ansible.builtin.user"]["append"]
                for t in identity
                if "ansible.builtin.user" in t
            )
        }
        play["tasks"][0]["ansible.builtin.assert"]["that"].append(
            "_test_identity_append == (mirum_identity_groups | length > 0)"
        )
        play["tasks"].append(
            next(
                t
                for t in self.configure
                if t["name"] == "Restart for changed secret bindings"
            )
        )
        # Darwin skips primary-group creation, so the user module actually runs
        # rather than taking Linux's check-mode shortcut for a new primary group.
        for system, family in (("Linux", "Debian"), ("Darwin", "Darwin")):
            with self.subTest(system=system):
                output = self.play(
                    play,
                    {"ansible_facts": {"system": system, "os_family": family}},
                    "--check",
                )
                self.assertNotIn("must-not-leak", output)
                self.assertIn("managed secret changed", output)

    def test_service_lifecycle(self):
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
                    for key in ("config", "state", "logs", "bin", "runtime", "service")
                }
            },
            "mirum_config": CONFIG,
            "mirum_artifact_source": str(self.artifacts),
        }
        play = {"roles": ["dimidiumlabs.mirum.service"]}
        output = self.play(play, variables, "--check", "--diff")
        self.assertNotIn("must-not-leak", output)
        self.assertFalse(root.exists())
        # A bad archive must never be extracted or installed.
        with (self.artifacts / f"mirum-amd64-linux-{VERSION}.tar.gz").open(
            "ab"
        ) as stream:
            stream.write(b"tampered")
        output = self.play(play, variables, expected=2)
        self.assertIn("mirum archive SHA-256 mismatch", output)
        self.assertNotIn("must-not-leak", output)
        self.assertFalse(root.exists())
        for manager, state, expected in (
            ("sysvinit", "started", 2),
            ("sysvinit", "stopped", 2),
            ("sysvinit", "present", 0),
            (None, "present", 0),
        ):
            with self.subTest(manager=manager, state=state):
                variables["ansible_facts"].pop("service_mgr", None)
                if manager:
                    variables["ansible_facts"]["service_mgr"] = manager
                variables["mirum_state"] = state
                output = self.play(play, variables, "--check", expected=expected)
                message = (
                    "started/stopped require systemd or OpenRC"
                    if expected
                    else "Would install mirum"
                )
                self.assertIn(message, output)
                self.assertFalse(root.exists())
        variables.update(
            mirum_state="absent", mirum_config=None, mirum_artifact_source="unused"
        )
        names = {
            "mirum-daemon",
            "mirum-monitor",
            "mirum-github-queue",
            "mirum-github-worker",
        }
        files = {f"bin/{name}": name for name in names | {"custom"}}
        files.update(
            {
                "runtime/.mirum-release": VERSION,
                "service": "unmanaged service",
                "config/mirum.json": "{}",
                "config/secrets/token": "retained credential",
            }
        )
        for name, contents in files.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(contents)
        self.play(play, variables, "--check")
        self.assertTrue((root / "bin/mirum-daemon").exists())
        self.assertTrue((root / "runtime").exists())
        self.play(play, variables)
        self.assertEqual({p.name for p in (root / "bin").iterdir()}, {"custom"})
        self.assertFalse((root / "runtime").exists())
        self.assertEqual((root / "service").read_text(), "unmanaged service")
        self.assertTrue((root / "config/mirum.json").exists())
        self.assertRegex(self.play(play, variables), r"\bchanged=0\b")
        variables["mirum_remove_data"] = True
        self.play(play, variables)
        self.assertFalse((root / "config/mirum.json").exists())
        self.assertEqual(
            (root / "config/secrets/token").read_text(), "retained credential"
        )


if __name__ == "__main__":
    unittest.main()
