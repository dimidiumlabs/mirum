Changelog
=========

Notable changes to Mirum, in the format of
`Keep a Changelog <https://keepachangelog.com/en/1.1.0/>`__. Versions follow
`Semantic Versioning <https://semver.org/>`__.

`Unreleased`_
-------------

Added
~~~~~

- Add explicit Ansible ``identity`` and ``secret`` roles, one account or secret
  per call. Deletion retains home/profile data unless explicitly requested;
  service removal retains independently managed identities and secrets.
- Resolve ``{secret: name}`` from secret role results and restart the service
  for referenced changes. Explicit Mirum sources remain unmanaged.
- Add ``mirum-daemon -config-check`` and ``-config-format``. Validate space identities
  and Unix home ownership/permissions without starting processes or resolving
  secrets; Ansible displays safe identity errors without exposing configuration.
- ``subcommand`` secret source, optional cache ``ttl`` for all secret sources,
  and externally signed GitHub App JWT authentication via ``jwt``.
- Add ``mirum components install``, ``list``, ``verify`` and ``remove``. The CLI
  downloads compatible monitor and driver archives for an explicit
  OS and architecture, verifies the signed checksum chain from the mirror and
  records them in the machine-written ``components.json``. The mirror URL and
  release signing key fingerprint are built in; the optional ``components``
  configuration section overrides them and the components file. A revoked
  signing key is rejected.
- Drain the daemon with ``SIGUSR1`` on Linux and macOS: stop acquisition, finish
  already accepted jobs, and then release queues and spaces. ``SIGTERM`` or
  ``SIGINT`` interrupts draining and requests cancellation.

Changed
~~~~~~~

- Update the bundled GitHub Actions runner from 2.338.2 to 2.339.0 and remove
  Node.js 20. Actions declaring ``node12``, ``node16`` or ``node20`` now run on Node.js 24.
- Send ``X-Is-Retry: 1`` when retrying GitHub Broker and Run Service requests.
- Rename the project to Mirum, with the Go module ``dimidiumlabs.io/mirum``,
  ``mirum-*`` executables and release archives, the ``dimidiumlabs.mirum``
  Ansible collection, and ``MIRUM_*`` environment variables. Service accounts,
  configuration and installation directories now use ``mirum``.
- Split Ansible installation and configuration into ``dimidiumlabs.mirum.package``
  and ``dimidiumlabs.mirum.config``. Run package before identity/secret preparation,
  then config. Use ``mirum_package_state`` (``present``/``absent``),
  ``mirum_config_state`` (``started``/``stopped``) and ``mirum_autostart``.
  Updated packages remain stopped with automatic startup disabled until config;
  up-to-date packages leave service settings unchanged. No compatibility roles
  or variable aliases remain.
- Install mirum on Linux with other init systems without managing a service;
  leave startup, shutdown and supervision to the operator.
- Remove legacy installation migrations and obsolete-artifact cleanup from
  the collection and Unix hooks; document only current-layout upgrades.
- Replace WinSW with native Windows SCM integration in ``mirum-daemon.exe``. Handle
  stop and pre-shutdown requests with graceful cleanup; write rotating service
  logs through ``slog``.
- Run the Windows service as the dedicated virtual account ``NT SERVICE\mirum``
  instead of ``LocalService``.
- Reread GitHub credentials on authentication renewal; require exactly one of
  ``app``, ``pat`` or ``jwt``.
- Re-license the GitHub driver, including its runner integration, tests, build
  files and patches, under MIT. Shared core and tooling remain BSD-3-Clause.
- Rename the space monitor executable from ``hrcs`` to ``mirum-monitor``.
- Use inherited control descriptors instead of filesystem sockets for monitor,
  queue and worker RPC. Pass read/write fd or handle values as two positional
  arguments; keep standard input, output and error independent of the protocol.
- Centralize shared local RPC limits and lifecycle, cleanup, retry and secret
  command timeouts in ``internal/config``.
- Reduce the per-message local gRPC limit from 64 MiB to 256 KiB in both
  directions, including serialized protobuf overhead.
- Isolate GitHub acquisition and execution in ``queue/main`` and
  ``worker/main`` driver processes. The ``mirum-daemon`` daemon coordinates
  acquisition and routes jobs to a separate ``mirum-monitor`` monitor for each space.
  The worker replaces ``hrcw-github``.
- Prepare space directories in ``mirum-monitor`` relative to its working directory.
  Give each process slot separate home, cache, temporary and work directories;
  start workers in the work directory and retain slot log directories on cleanup.
  Clear stale slots and space temporary files at startup, reset slot temporary
  files before each job, and expose storage paths through ``MIRUM_*`` variables.
- Pass runner settings and resource paths directly to the worker, without the
  former runner configuration environment variables. Ignore ``.env`` files
  rather than loading them into driver processes.
- Require an explicit ``type`` for each forge; ``github`` is no longer implied.
- Build the GitHub driver’s ``queue/main`` without cgo, like ``mirum-daemon`` and
  ``mirum-monitor``. Move the build flag ``//:bundled-dotnet`` to
  ``//drivers/github:bundled-dotnet``.
- Release each platform as separate component archives instead of one bundle:
  ``mirum-<os>-<arch>-any-<version>.tar.gz`` (``cli.tar`` and ``daemon.tar``),
  ``mirum-monitor-…`` (``monitor.tar``) and ``mirum-github-…`` (``queue.tar`` and
  ``worker.tar``, ABI ``gnu`` on Linux). Each part is an uncompressed tar archive.
  The component's ``manifest.json`` replaces ``TARGET`` and records the component
  identity. Each command in ``parts`` is relative to the root of its own archive.
  The build ``manifest.json`` moves to ``schemaVersion`` 2 and lists every
  component with its kind, name, OS, architecture and ABI.
  ``//:bundle`` builds a directory with the platform's named archives and
  ``manifest-<os>-<arch>.json``. ``//:release`` builds all six platforms locally
  or reads staged platform manifests with ``--config=prebuilt``. It merges the
  platform, Ansible and documentation manifests into ``manifest.json``. CI signs
  that file directly and publishes ``manifest.json.asc``. The CLI verifies the
  signature before reading the manifest. This replaces ``SHASUMS256`` and its signature.
- Publish the engine, monitor and GitHub driver together. Development releases
  include the Nope driver via ``--//:dev_components``. The signed release
  manifest and each archive declare a common ``protocol``. The monitor and
  drivers can be updated independently while the protocol matches.
- Install only the daemon and CLI from the engine archive, and the monitor
  and drivers with ``mirum components install``. The daemon verifies the
  recorded archives at startup and in ``-config-check``, unpacks the monitor and
  Worker into root-owned ``unpacked/<sha256>`` directories under its state that
  space accounts can read, and each queue into ``queue/<sha256>``. It no longer
  looks up component executables beside itself or in ``PATH``, and the
  ``directories.runtime`` setting is removed. The daemon configuration is
  ``daemon.json``. The Unix state directory is ``0711`` so space accounts can
  reach the unpacked components; on Windows, the config role grants them access
  to ``state\unpacked``.
- The Ansible package role installs the engine from the pinned build
  manifest. Set ``mirum_components`` to request components through the CLI.
  ``mirum_artifact_source`` is now a mirror root with ``packages.gpg`` and
  ``mirum/builds/<version>/``.

Fixed
~~~~~

- Confirm Windows process termination before reporting an access-denied error
  from killing an already exiting child as a cleanup failure.
- Retain jobs and their dependencies when finalization fails. Retry cleanup with
  escalation scoped to the affected queue or space; uncollectable resources
  trigger daemon shutdown and are reported rather than silently forgotten.
- Count development versions across the full first-parent history so new release
  tags cannot reset the counter and block publication.
- Isolate queue operation deadlines and cancellation from the shared session,
  so a timed-out Finish or Close does not lose unrelated job leases.
- Report invalid driver configuration explicitly and stop the daemon with a
  nonzero exit status after draining jobs, instead of retrying indefinitely.
- Preserve buffered terminal outcomes after worker exit and handle parent
  retirement racing the worker's final shutdown reply.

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

.. _Unreleased: https://github.com/dimidiumlabs/mirum/compare/v0.5.0...HEAD
.. _0.5.0: https://github.com/dimidiumlabs/mirum/compare/v0.4.0...v0.5.0
.. _0.4.0: https://github.com/dimidiumlabs/mirum/compare/v0.3.0...v0.4.0
.. _0.3.0: https://github.com/dimidiumlabs/mirum/compare/v0.2.0...v0.3.0
.. _0.2.0: https://github.com/dimidiumlabs/mirum/compare/v0.1.1...v0.2.0
.. _0.1.1: https://github.com/dimidiumlabs/mirum/compare/v0.1.0...v0.1.1
.. _0.1.0: https://github.com/dimidiumlabs/mirum/releases/tag/v0.1.0
