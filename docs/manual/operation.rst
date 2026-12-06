Operation
=========

Manage an installed host. For first-time setup, follow the
`Manual <./index.rst>`__. Configuration fields are described in the
`Configuration reference <../configuration.rst>`__.
For lifecycle changes, see `Upgrading <./upgrading.rst>`__ or
`Removal <./removal.rst>`__.

Contents
--------

- `Service management <#service-management>`__
- `Draining <#draining>`__
- `Workspaces and cleanup <#workspaces-and-cleanup>`__
- `Logs <#logs>`__

Service management
------------------

Before replacing configuration, run ``mirum-daemon -config-check -config PATH``;
use ``-config-format json`` for extensionless JSON. This validates configuration
and space identities without starting processes or resolving secrets. Ansible
performs this check automatically and displays safe identity errors only.
Start after configuring GitHub access. Restarting or stopping cancels active
jobs and cleans up workspaces; it does not wait for jobs to finish.

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator:

   .. code-block:: powershell

      Start-Service mirum
      Get-Service mirum

   Stop: ``Stop-Service mirum``. Restart: ``Restart-Service mirum``.
   The manually installed native service starts manually; use
   ``Set-Service mirum -StartupType Automatic`` if it should start at boot.
   The Ansible role enables automatic startup itself.

   macOS
   ~~~~~

   .. code-block:: sh

      sudo launchctl enable system/io.dimidiumlabs.mirum
      sudo launchctl bootstrap system /Library/LaunchDaemons/io.dimidiumlabs.mirum.plist
      sudo launchctl print system/io.dimidiumlabs.mirum

   Stop: ``sudo launchctl bootout system/io.dimidiumlabs.mirum``. To restart, boot out
   and bootstrap again. If already unloaded, only bootstrap is needed.

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   Enable at boot, start, and check status:

   .. code-block:: sh

      sudo systemctl enable --now mirum.service
      sudo systemctl status mirum.service

   Stop: ``sudo systemctl stop mirum.service``.
   Restart: ``sudo systemctl restart mirum.service``.

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo rc-update add mirum default
      sudo rc-service mirum start
      sudo rc-service mirum status

   Stop: ``sudo rc-service mirum stop``. Restart: ``sudo rc-service mirum restart``.

Draining
--------

On Linux and macOS, send ``SIGUSR1`` to **mirum-daemon only** to stop acquisition and
finish already accepted jobs before releasing queues and spaces:

.. code-block:: sh

   kill -USR1 <mirum-daemon-pid>

For the packaged systemd service:

.. code-block:: sh

   sudo systemctl kill --kill-who=main --signal=SIGUSR1 mirum.service

Drain has no additional overall time limit. Already accepted jobs waiting for a
slot may still start. A subsequent ``SIGTERM`` or ``SIGINT`` requests cancellation
instead of waiting for normal completion. Ordinary service stop/restart commands
still request cancellation; they do not initiate Drain.

Finalization errors can escalate cleanup for the affected queue or space, or stop
the daemon if that scope cannot be collected. Remaining cleanup obligations are
reported as errors, not treated as successful release. Loss of the daemon itself
still requires the service manager's external cleanup.

The daemon exits after draining. Check the service manager's restart policy before
using this for maintenance: supervision that restarts successful exits, such as
OpenRC's configured supervisor, may immediately start acquisition again.

Windows currently supports cancellation through native SCM stop and shutdown
requests, but not a separate drain request. Ctrl+Break is not a distinct drain
signal in Go.

Workspaces and cleanup
----------------------

Each runner slot owns a workspace and a process group. With ``ephemeral: true``, both are
cleaned up after the runner finishes. Otherwise, workspaces and their remaining build processes can be reused across
jobs during one daemon run. Each job still gets a new ephemeral runner
registration. Installed tools and caches outside the slot directories remain
on the host independently of this setting.

Graceful daemon shutdown expires all slots, including idle reusable ones:
remaining slot processes are killed and slot directories are deleted. Job
diagnostics are stored separately under ``<directories.logs>/jobs/`` and are not removed
with the workspaces. Log retention is managed by the administrator.

On all three platforms, process cleanup uses the inherited
``RUNNER_TRACKING_GROUP`` environment variable and is best effort. Windows also
retains a Job Object as a crash-cleanup safety net. A monitor retires its slots
when its connection to the daemon is lost. On Linux and macOS, descendant cleanup
cannot run if the owning monitor itself is killed with ``SIGKILL`` or crashes.

Logs
----

Daemon output:

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   The native service writes structured text logs through ``slog`` to
   ``<directories.logs>/mirum.log`` (by default
   ``C:\ProgramData\mirum\logs\mirum.log``). Rotation retains five backups of
   approximately 10 MiB each; individual records are never split between files.
   Child-process output is recorded with ``stream=stdout`` or ``stream=stderr``.
   Console launches keep their existing standard output and error streams.

   macOS
   ~~~~~

   - ``/Library/Logs/mirum/stdout.log``
   - ``/Library/Logs/mirum/stderr.log``

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo journalctl -u mirum.service -f

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   - ``/var/log/mirum/stdout.log``
   - ``/var/log/mirum/stderr.log``

Job logs are stored under ``<directories.logs>/jobs/`` as configured in ``daemon.json``.
Retain logs from a failed job before removing them; deleting a workspace does
not delete its diagnostic logs.
