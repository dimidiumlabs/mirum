Changelog
=========

Notable changes to Mirum, in the format of
`Keep a Changelog <https://keepachangelog.com/en/1.1.0/>`__. Versions follow
`Semantic Versioning <https://semver.org/>`__.

`Unreleased`_
-------------

`0.6.0`_ - 2026-12-14
---------------------

HRC is now Mirum. Upgrading from 0.5.0 requires a new installation layout,
a host account for each space and an updated configuration. The installer
does not migrate or remove the old HRC installation.

Changed
~~~~~~~

- **Installation.** Install the engine (CLI and daemon), then use
  ``mirum components install`` to add the monitor and GitHub driver.
  Components can be updated independently when their protocol versions match.
  A signed ``manifest.json`` replaces ``SHASUMS256``.
- **Configuration.** Use ``daemon.json``, set ``spaces[].user`` to an existing
  host account and specify ``forges[].type`` explicitly. Remove
  ``directories.runtime`` and ``directories.spaces``. Executables, service names,
  paths and environment variables now use ``mirum`` or ``MIRUM_*``.
- **Job isolation.** Monitors and workers run as the space user. On Unix the
  daemon runs as root and queues run as ``mirum``. Each space uses its account's
  home directory. At startup the monitor clears ``s/`` (slots) and ``t/``
  (temporary files) there. Use dedicated accounts to avoid losing unrelated files.
  Shorter paths help Windows tools that do not support long paths.
- **Ansible.** Replace the ``service`` role with ``dimidiumlabs.mirum.package``
  and ``dimidiumlabs.mirum.config``. Select components with ``mirum_components``.
  After installation or an update, the service stays stopped with autostart
  disabled until the config role runs.
- **Windows.** The daemon now runs as a native Windows service under
  ``NT SERVICE\mirum`` and handles shutdown requests without WinSW.
- **GitHub Actions.** Update the bundled runner from 2.338.2 to 2.339.0.
  Actions declaring Node.js 12, 16 or 20 now run on Node.js 24. Driver
  processes ignore ``.env`` files.
- **Integrations.** The Go module is now ``dimidiumlabs.io/mirum``. The GitHub
  driver uses the MIT license. The shared core and tooling remain BSD-3-Clause.
  Local RPC now uses inherited descriptors with a 256 KiB message limit.

Added
~~~~~

- Install ``dimidiumlabs.mirum`` from Ansible Galaxy. Use the new ``identity``
  and ``secret`` roles between ``package`` and ``config`` to manage accounts and
  credentials independently of the service.
- Check configuration, accounts and installed components with
  ``mirum-daemon -config-check``. Format configuration with ``-config-format``.
  Use ``mirum components list``, ``verify`` and ``remove`` to manage installed archives.
- Supply secrets through a ``subcommand``, set a cache ``ttl`` or provide an
  externally signed GitHub App JWT. Configure exactly one of ``app``, ``pat``
  or ``jwt``. The driver rereads credentials when renewing authentication.
- On Linux and macOS, send ``SIGUSR1`` to the daemon to finish accepted jobs
  before shutdown. Send ``SIGTERM`` or ``SIGINT`` to cancel them.
- Install on Linux with other init systems and manage service startup and
  shutdown yourself.

Fixed
~~~~~

- Keep unrelated job leases active when a queue operation times out.
  Report invalid driver configuration and exit after draining jobs.
- Preserve job results during worker shutdown and retry failed cleanup
  without losing track of resources.
- Fix Windows service reinstallation and avoid spurious cleanup errors
  when a child process is already exiting.
- Keep development version numbers increasing across releases.

`0.5.0`_ - 2026-11-22
---------------------

Added
~~~~~

- YAML configuration support alongside JSON.
- Versioned documentation site, including historical release documentation,
  an installation and operation manual, and the package signing key fingerprint.

Changed
~~~~~~~

- Replace the previous ``groups`` configuration with named ``spaces``, ``slots``
  and ``forges``. Spaces define resource budgets, slot pools define per-slot
  quotas and workspace lifetime, and forges connect GitHub scale sets to pools.
  Existing configurations must be migrated: ``id`` becomes ``instanceId``,
  ``reuseDirs`` is replaced by the inverse ``slots[].ephemeral``, and directory
  settings move to ``directories.runtime``, ``directories.spaces`` and
  ``directories.logs``. Group ``name`` becomes forge ``id``, and group ``quota``
  moves to its slot pool. Leave host capacity unassigned to replace ``reserve``.
  Slot pools default to reusable slots (``ephemeral: false``); set it explicitly
  to true to retain the previous default of cleaning up after every job.
- Allow multiple GitHub forges to share a slot pool's capacity and reusable
  workspaces. Currently, each space supports at most one slot pool.
- Rename the controller executable to ``hrcd`` and the GitHub Worker to
  ``hrcw-github``. Run each host space in a separate ``hrcs`` scheduler process,
  communicating with the controller over local gRPC. Update service definitions
  and install all three executables together when upgrading. Release archives
  and service names remain ``hrc``. The Ansible install role removes the obsolete
  ``hrc`` and ``hrc-worker`` binaries.
- Let the controller coordinate graceful shutdown under systemd with
  ``KillMode=mixed``, retaining whole-cgroup termination on shutdown timeout.
- Move the repository to the ``dimidiumlabs`` GitHub organization.
- Update Bazel to 9.3.2 and refresh Go, Python and CI dependencies.

Fixed
~~~~~

- Resolve ``hrcs`` and ``hrcw-github`` beside the real executable before falling
  back to PATH, so services with a minimal PATH can find the matching installed
  components, including when the controller is launched through a symlink.
- Handle child processes that exit during Windows process-group cleanup without
  reporting spurious cleanup failures.
- Improve propagation of slot and space failures and handling of jobs that
  cannot be started.

`0.4.0`_ - 2026-11-09
---------------------

Added
~~~~~

- Builtin Ansible collection with install and remove roles for Linux
  (systemd/OpenRC), macOS and Windows. The collection is included in
  ``SHASUMS256``; binary sources can be mirrored or vendored.
- Release metadata: a plain ``VERSION`` file in binary archives, a machine-readable
  ``manifest.json`` with artifact hashes and sizes, and a detached GPG signature
  for ``SHASUMS256``.
- Public release mirror at ``https://pkg.dimidiumlabs.io/hrc``, with immutable
  versioned builds and ``stable`` and ``dev`` channel manifests. GitHub Releases
  carry the same artifacts.

Changed
~~~~~~~

- Tie each slot's workspace and process group to the same lifetime. With
  ``reuseDirs``, workspaces and build servers survive between jobs, but controller
  shutdown now terminates remaining slot processes and removes all slot
  directories, including idle reusable slots. Without ``reuseDirs``, both are
  cleaned up after each runner.
- Replace bundled ``control`` and ``control.ps1`` scripts with explicit installation,
  upgrade and removal instructions in ``docs/installation.rst``, or the Ansible
  roles. Existing installations must use the new procedure for upgrades.
- Move documentation and the changelog to ``docs/``.
- Change the Go module path from ``gilti.dev/hrc`` to ``dimidiumlabs.io/hrc`` and move
  implementation packages from ``pkg/`` to ``internal/``; they are no longer
  available for external import.
- Use Bazel directly for builds, formatting, linting and license checks, without
  mise or the Aspect CLI. Workspace stamping no longer requires system Python.
- Update Go to 1.27.3, ``actions/scaleset`` to 0.5.0 and other build and runtime
  dependencies. Automate dependency and lock-file updates with Renovate.

Fixed
~~~~~

- Use the correct macOS launchd service ID, ``io.dimidiumlabs.hrc``.
- Stabilize Windows process startup and cleanup tests.

`0.3.0`_ - 2026-10-28
---------------------

Changed
~~~~~~~

- Update the bundled GitHub Actions runner from 2.338.0 to 2.338.2 and Node.js
  24 from 24.21.0 to 24.22.1.
- Supports building without a bundled .NET runtime.
- Separate the shared Worker runtime from per-job state:

  - Install ``hrc-worker`` beside ``hrc`` and share read-only resources across jobs
    instead of copying the runtime into each slot. Refresh the runtime on every
    upgrade, even at the same upstream version.

  - Pass Worker settings through ``RUNNER_CONFIG`` instead of writing a ``.runner``
    file.

  - Keep diagnostics under ``dirLogs/jobs/<jobId>``, one directory per job. Logs
    survive temporary workspace removal and slot reuse; retention is managed
    by the administrator.

  - Use each slot as the work root without a nested ``_work`` directory.
  - Existing configs require ``pathWorker`` and ``dirRunner`` updates; old
    installations and workspaces are retained for manual migration.

`0.2.0`_ - 2026-10-27
---------------------

Changed
~~~~~~~

- Build the .NET Worker and its dependencies directly with Bazel, including the
  .NET runtime in the release archive, instead of using upstream runner build
  scripts.
- Download and package Node.js 20 and 24 through Bazel, including musl variants
  on Linux. Ship only the Node.js executable and license from each distribution.
- Move platform-specific Worker process management into a shared process
  package, with tests for process startup and cleanup.

Added
~~~~~

- A changelog used to generate release notes.
- CI builds and tests for release branches.

`0.1.1`_ - 2026-10-20
---------------------

Fixed
~~~~~

- A cancelled job on Windows no longer stops hrc or interrupts other jobs: the
  Worker runs in a console of its own, away from the runner's Ctrl+C.

`0.1.0`_ - 2026-10-19
---------------------

Initial release of hrc, a controller for GitHub Actions runners on your own
Linux, macOS and Windows machines: one daemon per host with a declarative
config.

- **Runner scale sets.** Each job gets a fresh just-in-time runner from a scale
  set per configured group; label changes recreate the scale set.
- **Capacity from host resources.** Each runner takes ``quota`` (CPU and memory),
  the host keeps ``reserve``, and hrc runs as many runners as fit.
- **Warm directories.** With ``reuseDirs``, runners stay ephemeral but reuse their
  directories, so workspaces and build caches survive between jobs.
- **GitHub App or PAT**, with secrets from a file, an environment variable or
  the config.
- **Graceful shutdown**: running jobs are cancelled and reported before hrc
  exits.
- **Packaged as a service**: systemd or OpenRC, launchd, WinSW 2.x.

Builds for ``amd64`` and ``arm64`` on Linux, macOS and Windows, bundling GitHub
Actions runner 2.338.0, with checksums in ``SHASUMS256.txt`` and build provenance
attestations.

.. _Unreleased: https://github.com/dimidiumlabs/mirum/compare/v0.6.0...HEAD
.. _0.6.0: https://github.com/dimidiumlabs/mirum/compare/v0.5.0...v0.6.0
.. _0.5.0: https://github.com/dimidiumlabs/mirum/compare/v0.4.0...v0.5.0
.. _0.4.0: https://github.com/dimidiumlabs/mirum/compare/v0.3.0...v0.4.0
.. _0.3.0: https://github.com/dimidiumlabs/mirum/compare/v0.2.0...v0.3.0
.. _0.2.0: https://github.com/dimidiumlabs/mirum/compare/v0.1.1...v0.2.0
.. _0.1.1: https://github.com/dimidiumlabs/mirum/compare/v0.1.0...v0.1.1
.. _0.1.0: https://github.com/dimidiumlabs/mirum/releases/tag/v0.1.0
