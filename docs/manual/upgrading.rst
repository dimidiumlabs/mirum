Upgrading
=========

Schedule an interruption: upgrades restart the daemon, cancel active jobs,
and remove slots, including idle reusable ones. Keep configuration and secrets;
do not repeat the first-time configuration examples.

For a new host, follow `Installation <./installation.rst>`__ instead.
To uninstall hrc, see `Removal <./removal.rst>`__.

The daemon executable is now ``hrcd`` and the GitHub Worker is
``hrcp-github-worker`` (with ``.exe`` on Windows). When upgrading from a release using
``hrc`` and ``hrc-worker``, copy the new service definition as part of the
upgrade. The service PATH must include ``hrcd``, ``hrcm``, ``hrcp-github-queue``,
and ``hrcp-github-worker``. Release archives and service names remain ``hrc``.
The former ``hrcw-github`` binary is no longer needed: its C# implementation is
now the gRPC worker itself. The host-space monitor is now ``hrcm``; remove the
former ``hrcs`` binary if installed.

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

`Download, verify, and extract <./installation.rst#download>`__ a new release,
then run the commands below from its extracted directory.

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator:

   .. code-block:: powershell

      $installRoot = "$env:ProgramFiles\hrc"
      $dataRoot = "$env:ProgramData\hrc"
      Stop-Service hrc
      Remove-Item "$installRoot\lib\hrc" -Recurse -Force

   Repeat the `program file copy commands
   <./installation.rst#installation-1>`__. Do not recreate directories or
   configuration.

   Migrate the stopped service from WinSW to the native daemon in place.
   These commands also work for an already native service:

   .. code-block:: powershell

      $serviceCommand = '"{0}\hrcd.exe" -config "{1}\hrc.json"' -f $installRoot, $dataRoot
      $service = Get-CimInstance Win32_Service -Filter "Name='hrc'"
      $result = Invoke-CimMethod -InputObject $service -MethodName Change -Arguments @{PathName = $serviceCommand; StartName = 'NT SERVICE\hrc'}
      if ($result.ReturnValue -ne 0) { throw "Service update failed: $($result.ReturnValue)" }
      sc.exe failure hrc reset= 86400 actions= restart/10000
      sc.exe failureflag hrc 1
      sc.exe preshutdown hrc 60000
      Remove-Item "$installRoot\hrc-service.exe", "$installRoot\hrc-service.xml" -ErrorAction SilentlyContinue

   No wrapper or XML definition is needed. Use absolute configuration paths;
   the native service inherits SCM's working directory.

   When upgrading from ``LocalService``, remove the previous account's grants:

   .. code-block:: powershell

      icacls $installRoot /remove:g '*S-1-5-19'
      icacls $dataRoot /remove:g '*S-1-5-19'
      icacls "$dataRoot\state" /remove:g '*S-1-5-19'
      icacls "$dataRoot\logs" /remove:g '*S-1-5-19'

   Apply the directory ACL commands from the installation instructions for
   ``NT SERVICE\hrc``, then run ``Start-Service hrc``. The Ansible install
   role performs the native-service migration automatically.

   macOS
   ~~~~~

   Unload the service and remove the old runtime:

   .. code-block:: sh

      sudo ./scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/hrc

   Repeat the `file and launchd definition commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo launchctl bootstrap system /Library/LaunchDaemons/io.dimidiumlabs.hrc.plist

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement. Remove the old
   runtime:

   .. code-block:: sh

      sudo ./scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/hrc

   Repeat the `file and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo systemctl start hrc.service

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   The preinstall hook stops the service, retaining enablement. Remove the old
   runtime:

   .. code-block:: sh

      sudo ./scripts/preinstall.sh
      sudo rm -rf /usr/local/lib/hrc

   Repeat the `file and service installation commands
   <./installation.rst#installation-1>`__, then start:

   .. code-block:: sh

      sudo rc-service hrc start

For other Linux init systems, stop and start the daemon yourself.
Use `Operation <./operation.rst>`__ to check service status and logs afterward.

Group directory settings under ``directories``: ``dirBuilds`` becomes
``spaces``, ``dirLogs`` becomes ``logs``, and ``dirRunner`` becomes ``runtime``.
