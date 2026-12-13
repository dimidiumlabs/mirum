Upgrading
=========

Schedule an interruption: upgrades restart the daemon, cancel active jobs,
and remove slots, including idle reusable ones. Keep configuration and secrets;
do not repeat the first-time configuration examples.

For a new host, follow `Installation <./installation.rst>`__ instead.
To uninstall mirum, see `Removal <./removal.rst>`__.

This procedure assumes the current installation layout and service account.
The collection does not migrate legacy service definitions, accounts or
configuration formats, or remove obsolete executables.

Contents
--------

- `Ansible <#ansible>`__
- `Release archives <#release-archives>`__

Ansible
-------

Install a newer collection using the `collection download and verification
procedure <./installation.rst#ansible-collection>`__, then apply your existing
playbook. The collection pins the engine release. List the components to update
in ``mirum_components``. Use exact versions to keep them pinned. An unchanged
apply does not restart the service.

Release archives
----------------

`Download, verify, and extract <./installation.rst#download>`__ the new
release's engine archive, then run the commands below from the directory
where you extracted it. If the engine's protocol changes, update or remove
every recorded component with the old protocol before starting the daemon.
Otherwise the monitor and drivers can be updated independently. Install just
the requested component and restart the daemon. For example, on Linux with glibc:

.. code-block:: sh

   sudo mirum components install --os linux --arch "$arch" --abi gnu driver-github

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator:

   .. code-block:: powershell

      $installRoot = "$env:ProgramFiles\mirum"
      Stop-Service mirum

   Repeat the `program file copy and component installation commands
   <./installation.rst#installation-1>`__. Do not recreate directories or
   configuration.

   Start the existing native service:

   .. code-block:: powershell

      Start-Service mirum

   macOS
   ~~~~~

   Unload the service:

   .. code-block:: sh

      sudo ./engine/daemon/scripts/preinstall.sh

   Repeat the `file, component and launchd definition commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo launchctl bootstrap system /Library/LaunchDaemons/io.dimidiumlabs.mirum.plist

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement:

   .. code-block:: sh

      sudo ./engine/daemon/scripts/preinstall.sh

   Repeat the `file, component and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo systemctl start mirum.service

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement:

   .. code-block:: sh

      sudo ./engine/daemon/scripts/preinstall.sh

   Repeat the `file, component and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo rc-service mirum start

For other Linux init systems, stop and start the daemon yourself.
Use `Operation <./operation.rst>`__ to check service status and logs afterward.
