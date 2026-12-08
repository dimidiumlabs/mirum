Configuration
=============

mirum reads the file supplied with ``mirum-daemon -config PATH``. Its extension selects
the format: ``.json``, ``.yaml`` or ``.yml``. Configuration is read
at startup; restart the service to apply changes. For installation examples,
see `Installation <./manual/installation.rst>`__. Restarting cancels active jobs and
removes all slots.

``instanceId``, forge, slot pool and space ``id`` values, and their references
must match ``[A-Za-z][A-Za-z0-9_-]*``: an ASCII letter first, then ASCII letters,
digits, underscores or hyphens.

For example, a manual YAML config can be started with
``sudo mirum-daemon -config daemon.yaml`` on Unix:

.. code-block:: yaml

   instanceId: build-01
   spaces:
     - id: build
       type: host
       user: mirum-build
       resources: {cpu: 8, memory: 16GiB}
   slots:
     - id: workers
       space: build
       type: pgroup
       ephemeral: true
       quota: {cpu: 2, memory: 4GiB}
   forges:
     - id: project-builds
       type: github
       slot: workers
       url: https://github.com/OWNER/REPO
       pat: {type: env, value: GITHUB_TOKEN}

Contents
--------

- `Host settings <#host-settings>`__
- `Components <#components>`__
- `Spaces and forges <#spaces-and-forges>`__
- `GitHub provider <#github-provider>`__
- `Resources <#resources>`__
- `Secrets <#secrets>`__
- `Ansible variables <#ansible-variables>`__
- `Command line <#command-line>`__

Host settings
-------------

.. list-table::
   :header-rows: 1

   * - Field
     - Default
     - Meaning
   * - ``instanceId``
     - Required
     - Daemon instance identifier used in GitHub sessions and runner names. Give each instance a distinct ID.
   * - ``spaces``
     - No spaces
     - Named environments and their resource budgets.
   * - ``slots``
     - No slot pools
     - Named pools of identical slots, each assigned to one space.
   * - ``forges``
     - No forges
     - Named provider connections, each assigned to one slot pool.
   * - ``directories.logs``
     - ``./mirum/log``
     - Parent of per-job diagnostics under ``jobs/``.

Relative paths use the daemon's working directory, not the config file's
directory, except on Unix where provider credential file paths use the ``mirum``
account's home. The supplied services use their state directory
as working directory. Keep state and job directory paths free of spaces on macOS.
The Ansible role supplies installation-specific defaults for these paths;
the table above describes the daemon's own defaults.

Components
----------

The daemon starts the monitor and providers from component archives that
``mirum components install`` downloads and records in the components file. At
startup, and with ``-config-check``, the daemon verifies every recorded archive
against its SHA-256 and the daemon version, and requires the monitor when spaces
are configured and a provider for each forge type. It unpacks what it runs into
``unpacked`` and ``queue`` under its working directory and removes unpacked
directories that are no longer recorded. Each component must be recorded once
for the host platform; install a single Linux ABI.

The optional ``components`` section changes where the CLI and the daemon find
components. The CLI reads it from the daemon configuration in the default
configuration directory, or from ``--config``.

.. list-table::
   :header-rows: 1

   * - Field
     - Default
     - Meaning
   * - ``components.file``
     - ``components.json`` beside the configuration file
     - The machine-written components file. Archive paths in it are absolute,
       or relative to its directory. A relative ``file`` uses the working directory.
   * - ``components.mirror``
     - Built in, ``https://pkg.dimidiumlabs.io`` for releases
     - HTTP(S) URL or absolute directory with ``packages.gpg`` and
       ``mirum/builds/<version>/``, as published.
   * - ``components.signingKey``
     - Built in, the release signing key
     - Fingerprint of the key that signs ``SHASUMS256``. The CLI rejects a
       revoked key.

The CLI installs components of its own version only:

- ``mirum components install --os OS --arch ARCH [--abi ABI,...] [COMPONENT...]``
  downloads, verifies and records the monitor and every provider, or the named
  components, such as ``provider-github``. ``--archives`` selects the archive
  directory, ``archives`` under the state directory by default; ``--mirror`` and
  ``--signing-key`` override the configuration.
- ``mirum components list`` shows the recorded components.
- ``mirum components verify`` checks the recorded archives as the daemon does.
- ``mirum components remove --os OS --arch ARCH [--abi ABI,...] [COMPONENT...]``
  forgets components and deletes their archives.

``--json`` prints the result as JSON. Restart the daemon after changing components.

Spaces and forges
-----------------

Each forge names one slot pool; several forges can share it. Each pool names one
space. Currently, at most one pool may reference a space. This is an implementation
restriction, not a requirement of the configuration model. A space without a pool
is not started. The supported implementations are host spaces and process-group slots.

.. code-block:: yaml

   instanceId: build-01
   spaces:
     - id: build
       type: host
       user: mirum-build
       resources:
         cpu: 8
         memory: 16GiB
   slots:
     - id: workers
       space: build
       type: pgroup
       quota:
         cpu: 2
         memory: 4GiB
       ephemeral: false
   forges:
     - id: project-builds
       slot: workers
       type: github
       url: https://github.com/OWNER/REPO
       pat:
         type: env
         value: GITHUB_TOKEN

``resources`` is the space budget, and pool ``quota`` is the allocation per slot.
An omitted budget dimension uses the full host capacity.
Space budgets must fit together within that capacity. Values are fixed until
restart. Each space requires ``user``, an existing host account. Startup and
``-config-check`` resolve the account and inspect its home/profile directory.
On Unix it must not be root, the mirum account, or a member of the mirum group;
HOME must be owned by the account and not writable by group or others.
The monitor
runs as that user in its home directory and prepares ``c/`` (cache), ``t/``
(temporary files), ``s/`` (slots), ``l/space/``, ``l/slots/``, and
``l/jobs/``. Each slot has ``c/``, ``t/``, and ``w/`` (work) under
``s/NAME/``; workers start in ``w/``. The one-letter names keep paths short
for Windows tools without long-path support. Slot names are four Crockford
base32 digits in lower case (``0000``, ``0001``, ..., ``zzzz``) that count up
and sort in creation order. The last name issued is kept in
``.mirum-last-slot`` in the space root, so names do not repeat while the space
exists; if that file is lost, counting resumes after the highest name in ``s/``
and ``l/slots/``. At startup the monitor clears
``t/`` and old ``s/``; before each job it clears that slot's ``t/``. Space
cache and logs survive these cleanups. Job diagnostics go to
``l/jobs/JOB_ID/``; ``l/slots/NAME/`` survives slot destruction.

Workers inherit ``MIRUM_VERSION``, ``MIRUM_SPACE_TYPE``, ``MIRUM_SLOT_TYPE``, and
absolute paths in ``MIRUM_SPACE_DIR_CACHE``, ``MIRUM_SPACE_DIR_LOG``,
``MIRUM_SPACE_DIR_TMP``, ``MIRUM_SLOT_DIR_CACHE``, ``MIRUM_SLOT_DIR_LOG``, and
``MIRUM_SLOT_DIR_TMP``. These describe the layout; they do not yet change
``HOME``, XDG directories, or the runner's temporary directory.

``ephemeral`` in the slot pool defaults to false (reusable slots). Set it to true to
destroy each slot after its Run. The current space type is ``host`` and slot
type is ``pgroup``; these are also the defaults when omitted.

Each forge has a unique ``id``, a ``slot`` reference, a required provider
``type``, and provider-specific fields at the same level. Currently ``github``
is supported.
Reusable slots can pass between forges sharing a pool. Use separate spaces
to keep their workspaces separate.

GitHub provider
---------------

The following fields belong directly to a GitHub forge.
The common forge ``id`` is used as the GitHub scale set name.

.. list-table::
   :header-rows: 1

   * - Field
     - Default
     - Meaning
   * - ``url``
     - Required
     - Full repository or organization URL, for example ``https://github.com/OWNER/REPO``.
   * - ``group``
     - ``default``
     - GitHub runner group containing the scale set. Organization policies determine which repositories can use it.
   * - ``labels``
     - Scale set name
     - With no explicit labels, jobs select the scale set by ``id``. Otherwise only the configured labels are used.
   * - ``pat``
     - Not set
     - PAT described by a secret object.
   * - ``app``
     - Not set
     - GitHub App credentials: ``clientId`` (string), ``installationId`` (positive integer), and ``privateKey`` (secret object).
   * - ``jwt``
     - Not set
     - Externally signed GitHub App JWT: ``installationId`` (positive integer) and ``token`` (secret object).
   * - ``runnerVersion``
     - Runner version pinned at build time
     - GitHub Runner protocol version advertised by this queue.

Supply exactly one of ``pat``, ``app`` or ``jwt``.
See `GitHub access <./manual/github-auth.rst>`__ for credential setup and permissions.
Changing labels recreates the scale set on startup, rather than updating it in
place. Other hosts using the same scale set should agree on its labels.
There are no automatic ``self-hosted``, OS, or architecture labels; include
those explicitly if you want to route by them. See
`Workflow configuration <./manual/workflows.rst>`__ for examples.

Resources
---------

Space ``resources`` and slot ``quota`` each accept ``cpu`` and ``memory``:

.. code-block:: yaml

   resources:
     cpu: 8
     memory: 16GiB
   quota:
     cpu: 2
     memory: 4GiB

- ``cpu`` is a non-negative number of logical CPU threads, including fractions.
- ``memory`` is a string containing integer bytes or an integer followed
  by ``KiB``, ``MiB``, ``GiB``, or ``TiB``, for example ``4GiB``.
- Zero or an omitted quota field leaves that resource unaccounted.

Each space divides its resource budget by its per-slot quota, rounding down.
The smallest result is its concurrency limit, shared by the forges assigned
to that space. Startup fails if the budget cannot hold one slot. Leave part
of the host capacity unassigned to keep it available for the system.

These are scheduling values, **not enforced CPU or memory limits**. Capacity
is calculated at startup, not continuously adjusted to currently free memory.
Idle reusable slots can retain processes even though they do not occupy a busy
runner slot. See `Workspaces and cleanup
<./manual/operation.rst#workspaces-and-cleanup>`__ for slot lifetime.

Secrets
-------

``pat``, ``app.privateKey`` and ``jwt.token`` use the same object format:

.. code-block:: yaml

   type: file
   value: /etc/mirum/secrets/github-token

.. list-table::
   :header-rows: 1

   * - ``type``
     - Meaning of ``value``
   * - ``file``
     - Path to a file readable by the queue account (``mirum`` on Unix).
   * - ``env``
     - Name of an environment variable in the daemon's environment.
   * - ``inline``
     - The secret itself. Anyone who can read the configuration can read it.

For ``type: subcommand``, replace ``value`` with ``command: [executable, arg, ...]``.
The command runs without a shell; stdout is the secret. ``timeout`` defaults to ``30s``.

Every source accepts a cache ``ttl``, such as ``5m``; omitted or zero disables
caching. Expired values are reread on demand, not on a timer.

External JWTs require RS256 and ``iss``, ``iat``, ``exp`` claims. JWTs with less
than 30 seconds remaining are reread regardless of TTL.

Leading and trailing whitespace is removed from secret values; an empty secret
is an error. Services do not inherit your interactive shell's ``GITHUB_TOKEN``.
Jobs execute as the configured space account and can access that account's
credentials and readable secret files.

Ansible variables
-----------------

.. list-table::
   :header-rows: 1

   * - Variable
     - Default
     - Meaning
   * - ``mirum_package_state``
     - ``present``
     - Package: install/update or use ``absent`` to stop and remove. Changed installations remain stopped with automatic startup disabled; up-to-date installations are untouched.
   * - ``mirum_config_state``
     - ``started``
     - Config: enforce ``started`` or ``stopped`` after applying configuration. Does not install or update binaries.
   * - ``mirum_autostart``
     - ``true``
     - Config: start at boot, independently of current process state.
   * - ``mirum_config``
     - ``{}``
     - Config: mapping written as JSON and validated by the installed ``mirum-daemon -config-check``. Not read by package.
   * - ``mirum_artifact_source``
     - Mirror embedded by release CI
     - HTTP(S) URL or absolute directory on the Ansible controller with the mirror layout: ``packages.gpg`` and ``mirum/builds/<version>/``.
   * - ``mirum_components``
     - ``[]``
     - Package: component slugs to install, such as ``provider-github``; empty installs the monitor and every provider. Linux hosts get the glibc builds.
   * - ``mirum_remove_data``
     - ``false``
     - With ``absent``, also delete ``daemon.json``, ``components.json``, state and logs at default locations. Secret files are retained.

The config role supplies ``directories.logs`` and an absolute
``components.file``; ``mirum_config`` can override them, but package installs
components at the default location before the configuration exists. Logical secret references are resolved before
writing the configuration; other fields pass through unchanged.
Removal does not require configuration or release artifacts.

Call ``dimidiumlabs.mirum.identity`` per account with ``mirum_identity_name``;
``mirum_identity_state`` defaults to ``present``. Optional ``mirum_identity_home``
selects a Unix home; ``mirum_identity_groups: []`` adds memberships. After stopping
jobs, use ``absent`` to delete; home/profile stays unless ``mirum_identity_remove_home: true``.

Call ``dimidiumlabs.mirum.secret`` per simple filename with ``mirum_secret_name``
and ``mirum_secret_value``; backend defaults to ``file`` (the only backend).
``mirum_secret_state`` defaults to ``present``; ``absent`` deletes the file.
The role publishes ``source``, ``state`` and ``changed`` in ``mirum_secret_results``
without contents. Config resolves ``{secret: name}`` and restarts for referenced
changes; standalone secret calls do not. Explicit sources remain unmanaged.
Values are plaintext on disk; writes suppress logs/diffs and are not transactional
with config installation.

Each collection pins a release: the controller archive's checksum, and through
the CLI, the release signing key. To vendor binaries, copy ``packages.gpg`` and
``mirum/builds/<version>/`` with ``manifest.json``, ``SHASUMS256``,
``SHASUMS256.asc`` and the archives, keeping their names, and set
``mirum_artifact_source`` to the copy's root. Package copies the files for the
host to it. Changing the source does not disable verification. There is no
separate binary version override.

Command line
------------

- ``mirum-daemon -config PATH`` starts the daemon using the specified config file.
- ``mirum-daemon -config-check -config PATH`` validates configuration, space identities and components.
- ``mirum-daemon -version`` prints the build version.
- ``mirum-daemon -help`` shows the available flags.
