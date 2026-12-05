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
playbook. The collection pins the binary release; there is no independent
binary version override. An unchanged apply does not restart the service.

Release archives
----------------

`Download, verify, and extract <./installation.rst#download>`__ the new
release's archives, then run the commands below from the directory where you
extracted them.

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator:

   .. code-block:: powershell

      $installRoot = "$env:ProgramFiles\mirum"
      Stop-Service mirum
      Remove-Item "$installRoot\lib\mirum" -Recurse -Force

   Repeat the `program file copy commands
   <./installation.rst#installation-1>`__. Do not recreate directories or
   configuration.

   Start the existing native service:

   .. code-block:: powershell

      Start-Service mirum

   macOS
   ~~~~~

   Unload the service and remove the old runtime:

   .. code-block:: sh

      sudo ./controller/scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/mirum

   Repeat the `file and launchd definition commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo launchctl bootstrap system /Library/LaunchDaemons/io.dimidiumlabs.mirum.plist

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement. Remove the old
   runtime:

   .. code-block:: sh

      sudo ./controller/scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/mirum

   Repeat the `file and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo systemctl start mirum.service

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement. Remove the old
   runtime:

   .. code-block:: sh

      sudo ./controller/scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/mirum

   Repeat the `file and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo rc-service mirum start

For other Linux init systems, stop and start the daemon yourself.
Use `Operation <./operation.rst>`__ to check service status and logs afterward.
