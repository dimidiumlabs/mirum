Installation
============

First `prepare the host <./host-preparation.rst>`__ and
`set up GitHub access <./github-auth.rst>`__. Ansible is recommended;
release archives are the most portable alternative. Both routes end with a
configured service ready for `workflow configuration <./workflows.rst>`__.
For an existing installation, see `Upgrading <./upgrading.rst>`__ or
`Removal <./removal.rst>`__.

Contents
--------

- `Ansible collection <#ansible-collection>`__
- `Manual installation <#manual-installation>`__

  - `Download <#download>`__
  - `Install files and services <#installation-1>`__
  - `Configure and start <#configure-and-start>`__

Ansible collection
------------------

The ``dimidiumlabs.mirum`` collection provides ``package`` for installation,
updates and removal, ``config`` for configuration and explicit service state,
``identity`` for one space account per call, and ``secret`` for one credential
per call. Run package, identity, secret and config in that order; no role invokes
the others. Identity and secret preparation can use the installed CLI without
requiring a running daemon.
Each collection archive pins the filenames and SHA-256 hashes of one mirum
release's binaries. On the Ansible controller (Linux or macOS), use a fresh
working directory with ``curl`` installed to download and install the collection
for this version of mirum:

.. code-block:: sh

   release="https://pkg.dimidiumlabs.io/mirum/builds/@MIRUM_VERSION@"
   archive="ansible-collection-@MIRUM_VERSION@.tar.gz"

   curl -fLO "$release/$archive" -O "$release/SHASUMS256"
   case $(uname -s) in
       Darwin) shasum -a 256 -c --ignore-missing SHASUMS256 ;;
       *) sha256sum -c --ignore-missing SHASUMS256 ;;
   esac

Stop if download or checksum verification fails.
Verify the `checksum signature <#verify-the-checksum-signature>`__ before
installing the collection; the embedded checksums verify the binaries, not
the collection itself. After verification, install the collection:

.. code-block:: sh

   ansible-galaxy collection install "./$archive"

An HTTPS URL to the archive, including a mirror or S3, can also be used as a
``type: url`` entry in a collection ``requirements.yml``. Verify the archive
before handing it to automated installation.

Requires Ansible Core 2.18+, ``ansible.windows`` 3+ for Windows, gathered host
facts, and administrative access. Check `host preparation
<./host-preparation.rst>`__ for management connections and workload requirements.
The package role installs Linux native Worker dependencies; config prepares
Windows service privileges and space execution access. Build tools, Docker,
OS updates, and SSH configuration remain operator policy.

On Linux, automatic service management supports systemd and OpenRC. With any
other init system, package manages files without a service definition or
process management; config requires a supported service manager. Stop mirum
yourself before updates or removal, and arrange configuration, startup and
supervision separately.

Configure and deploy
~~~~~~~~~~~~~~~~~~~~

For a Linux host using a PAT, save this as ``mirum.yml`` and replace the repository
URL. Prepare the token using `GitHub access <./github-auth.rst>`__.

.. code-block:: yaml

   - hosts: all
     become: true
     vars_prompt:
       - name: github_token
         prompt: GitHub PAT
         private: true
     roles:
       - role: dimidiumlabs.mirum.package
       - role: dimidiumlabs.mirum.identity
         vars:
           mirum_identity_name: mirum-build
       - role: dimidiumlabs.mirum.secret
         vars:
           mirum_secret_name: github-token
           mirum_secret_value: "{{ github_token }}"
       - role: dimidiumlabs.mirum.config
         vars:
           mirum_config:
             instanceId: build-01
             spaces:
               - id: build
                 type: host
                 user: mirum-build
             slots:
               - id: workers
                 space: build
                 type: pgroup
                 quota: { cpu: 1, memory: 1GiB }
                 ephemeral: true
             forges:
               - id: mirum-builds
                 slot: workers
                 type: github
                 url: https://github.com/YOUR-OWNER/YOUR-REPO
                 pat: { secret: github-token }

Run it with your host and SSH user (keep the comma after the hostname):

.. code-block:: sh

   ansible-playbook -i 'YOUR-HOST,' -u YOUR-SSH-USER --ask-become-pass mirum.yml

The prompt reads the PAT without storing it in the playbook. Call identity and
secret after package and before config; externally managed accounts need no identity call.
The config role resolves ``{secret: github-token}`` from the secret role result
and restarts for changes. For unattended use, supply values through Vault.

The same logical reference works on macOS and Windows. On Windows, connect as
an administrator and omit ``become`` and ``--ask-become-pass``. Configure the
Ansible connection for the host's SSH/PowerShell or WinRM transport.
For GitHub App authentication, substitute the ``app`` mapping and private key
described in `GitHub access <./github-auth.rst#github-app>`__.
Choose a distinct host ID and quotas appropriate for each machine.

Package defaults to ``mirum_package_state: present``; use ``absent`` to remove.
An up-to-date installation leaves service state and startup settings unchanged.
Installation or update stops the service and disables automatic startup and
Windows recovery until config runs. If a later preparation step fails, the
service remains stopped; there is no automatic rollback or restart.

Config defaults to ``mirum_config_state: started`` and ``mirum_autostart: true``.
Use ``stopped`` to leave the service stopped. Configuration changes restart only
when the service should run, cancelling jobs and cleaning workspaces.
``--check`` skips configuration when no completed installation exists.

See `Ansible variables <../configuration.rst#ansible-variables>`__ for overrides,
deletion and vendored binaries. On Windows, ``mirum-daemon.exe`` runs directly as a native
Windows service; no service wrapper is required.

Default target paths:

.. list-table::
   :header-rows: 1

   * - OS
     - Config/secrets parent
     - State
     - Logs
   * - Linux
     - ``/etc/mirum``
     - ``/var/lib/mirum``
     - ``/var/log/mirum``
   * - macOS
     - ``/usr/local/etc/mirum``
     - ``/usr/local/var/mirum``
     - ``/Library/Logs/mirum``
   * - Windows
     - ``C:\ProgramData\mirum``
     - ``C:\ProgramData\mirum\state``
     - ``C:\ProgramData\mirum\logs``


The host is now ready for `its first workflow <./workflows.rst>`__.
For later changes, see `Operation <./operation.rst>`__.

Manual installation
-------------------

Use a fresh working directory and the same shell session. A release consists
of component archives: the controller (daemon, service definitions and hooks),
the monitor and the GitHub provider. Download and verify the archives for your
platform, install their files, then configure and start the service below.

Download
~~~~~~~~

.. tabs::
   :group: operating-system

   Windows
   ~~~~~~~

   On Windows, run PowerShell as Administrator:

   .. code-block:: powershell

      $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
      $arch = switch ($machine) { AMD64 { 'amd64' } ARM64 { 'arm64' } }

      $release = "https://pkg.dimidiumlabs.io/mirum/builds/@MIRUM_VERSION@"
      $controller = "mirum-controller-windows-$arch-any-@MIRUM_VERSION@.tar.gz"
      $monitor = "mirum-monitor-windows-$arch-any-@MIRUM_VERSION@.tar.gz"
      $provider = "mirum-provider-github-windows-$arch-any-@MIRUM_VERSION@.tar.gz"
      Invoke-WebRequest "$release/SHASUMS256" -OutFile SHASUMS256
      foreach ($archive in $controller, $monitor, $provider) {
          Invoke-WebRequest "$release/$archive" -OutFile $archive
          Get-FileHash $archive -Algorithm SHA256
      }

   Compare each hash with the archive's entry in ``SHASUMS256`` before continuing.

   macOS
   ~~~~~

   Requires ``curl``:

   .. code-block:: sh

      case $(uname -m) in x86_64) arch=amd64 ;; arm64) arch=arm64 ;; esac
      release="https://pkg.dimidiumlabs.io/mirum/builds/@MIRUM_VERSION@"
      controller="mirum-controller-darwin-$arch-any-@MIRUM_VERSION@.tar.gz"
      monitor="mirum-monitor-darwin-$arch-any-@MIRUM_VERSION@.tar.gz"
      provider="mirum-provider-github-darwin-$arch-any-@MIRUM_VERSION@.tar.gz"
      curl -fL -O "$release/SHASUMS256" -O "$release/$controller" \
          -O "$release/$monitor" -O "$release/$provider"
      shasum -a 256 -c --ignore-missing SHASUMS256

   Linux
   ~~~~~

   Requires ``curl``:

   .. code-block:: sh

      case $(uname -m) in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; esac
      release="https://pkg.dimidiumlabs.io/mirum/builds/@MIRUM_VERSION@"
      controller="mirum-controller-linux-$arch-any-@MIRUM_VERSION@.tar.gz"
      monitor="mirum-monitor-linux-$arch-any-@MIRUM_VERSION@.tar.gz"
      provider="mirum-provider-github-linux-$arch-gnu-@MIRUM_VERSION@.tar.gz"
      curl -fL -O "$release/SHASUMS256" -O "$release/$controller" \
          -O "$release/$monitor" -O "$release/$provider"
      sha256sum -c --ignore-missing SHASUMS256

Stop if download or checksum verification fails.

.. _verify-the-checksum-signature:

**Verify the checksum signature**

Import the `signing key <https://pkg.dimidiumlabs.io/packages.gpg>`__ into GPG
and independently confirm its `fingerprint <../index.rst#package-signing>`__.
Verify the signature in the same shell used for the download:

.. tabs::
   :group: command-shell
   :label: Command shell

   PowerShell
   ~~~~~~~~~~

   .. code-block:: powershell

      Invoke-WebRequest "$release/SHASUMS256.asc" -OutFile SHASUMS256.asc
      gpg --verify SHASUMS256.asc SHASUMS256

   POSIX shell
   ~~~~~~~~~~~

   .. code-block:: sh

      curl -fLO "$release/SHASUMS256.asc"
      gpg --verify SHASUMS256.asc SHASUMS256


Stop on a bad signature or an unverified signing key. Before extracting, match
each archive's checksum against the signed ``SHASUMS256``.

**Optional: verify build provenance**

With `GitHub CLI <https://cli.github.com/>`__, in either shell:

.. code-block:: sh

   gh attestation verify "$controller" -R dimidiumlabs/mirum
   gh attestation verify "$monitor" -R dimidiumlabs/mirum
   gh attestation verify "$provider" -R dimidiumlabs/mirum


**Extract the archives**

Extract each component into its own directory:

.. tabs::
   :group: command-shell
   :label: Command shell

   PowerShell
   ~~~~~~~~~~

   .. code-block:: powershell

      New-Item -ItemType Directory mirum-install\controller, mirum-install\monitor, mirum-install\provider-github | Out-Null
      Set-Location mirum-install
      tar -xzf "..\$controller" -C controller
      tar -xzf "..\$monitor" -C monitor
      tar -xzf "..\$provider" -C provider-github

   POSIX shell
   ~~~~~~~~~~~

   .. code-block:: sh

      mkdir -p mirum-install/controller mirum-install/monitor mirum-install/provider-github
      cd mirum-install
      tar -xzf "../$controller" -C controller
      tar -xzf "../$monitor" -C monitor
      tar -xzf "../$provider" -C provider-github


.. _installation-1:

Installation
~~~~~~~~~~~~

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator. The daemon integrates directly with the
   Windows Service Control Manager; no additional executable is needed.

   .. code-block:: powershell

      $installRoot = "$env:ProgramFiles\mirum"
      $dataRoot = "$env:ProgramData\mirum"

   Create directories on the first installation:

   .. code-block:: powershell

      New-Item -ItemType Directory -Path $installRoot, "$installRoot\lib", $dataRoot, "$dataRoot\secrets", "$dataRoot\state", "$dataRoot\logs" | Out-Null

   Copy the program files:

   .. code-block:: powershell

      Copy-Item .\controller\mirum.exe, .\controller\mirum-daemon.exe, .\monitor\monitor\mirum-monitor.exe, .\provider-github\queue\mirum-github-queue.exe, .\provider-github\worker\mirum-github-worker.exe -Destination $installRoot -Force
      Copy-Item .\provider-github\worker -Destination "$installRoot\lib\mirum" -Recurse
      Remove-Item "$installRoot\lib\mirum\mirum-github-worker.exe"

   Register the native service on the first installation only:

   .. code-block:: powershell

      $serviceCommand = '"{0}\mirum-daemon.exe" -config "{1}\mirum.json"' -f $installRoot, $dataRoot
      New-Service -Name mirum -BinaryPathName $serviceCommand -DisplayName mirum -Description 'Mirum' -StartupType Manual
      sc.exe config mirum obj= 'NT SERVICE\mirum'
      sc.exe failure mirum reset= 86400 actions= restart/10000
      sc.exe failureflag mirum 1
      sc.exe preshutdown mirum 60000

   Use absolute paths in the service configuration: unlike a console launch,
   the service inherits SCM's working directory. Stop and system pre-shutdown
   requests cancel active jobs and allow up to 60 seconds for cleanup.

   The service and queues use the virtual account ``NT SERVICE\mirum``;
   spaces use the existing accounts named by ``spaces[].user``, which need
   read/execute access to the installation. SYSTEM and Administrators retain
   full access.

   .. code-block:: powershell

      icacls $installRoot /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\mirum:(OI)(CI)RX'
      icacls $dataRoot /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\mirum:(OI)(CI)RX'
      icacls "$dataRoot\state" /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\mirum:(OI)(CI)M'
      icacls "$dataRoot\logs" /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\mirum:(OI)(CI)M'

   macOS
   ~~~~~

   The preinstall hook prepares the account and directories and unloads an
   existing launchd service.

   .. code-block:: sh

      sudo ./controller/scripts/preinstall.sh
      sudo install -d -m 0755 -o root -g wheel /usr/local/bin /usr/local/lib/mirum
      sudo install -m 0755 -o root -g wheel controller/mirum controller/mirum-daemon monitor/monitor/mirum-monitor \
          provider-github/queue/mirum-github-queue provider-github/worker/mirum-github-worker /usr/local/bin/
      sudo cp -R provider-github/worker/. /usr/local/lib/mirum/
      sudo rm /usr/local/lib/mirum/mirum-github-worker
      sudo chown -R root:wheel /usr/local/lib/mirum
      sudo chmod -R u=rwX,go=rX /usr/local/lib/mirum
      sudo install -m 0644 -o root -g wheel controller/services/io.dimidiumlabs.mirum.plist /Library/LaunchDaemons/io.dimidiumlabs.mirum.plist
      sudo plutil -lint /Library/LaunchDaemons/io.dimidiumlabs.mirum.plist

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   .. include:: _includes/install-linux.rst

   .. code-block:: sh

      sudo install -m 0644 -o root -g root controller/services/mirum.systemd /etc/systemd/system/mirum.service
      sudo systemctl daemon-reload

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   .. include:: _includes/install-linux.rst

   .. code-block:: sh

      sudo install -m 0755 -o root -g root controller/services/mirum.alpine /etc/init.d/mirum

Other Linux init systems require manual service setup.


Configure and start
~~~~~~~~~~~~~~~~~~~

First installation only: replace the host ID, repository URL, and token source
path. These examples use a file-based PAT. For GitHub App authentication,
substitute the ``app`` mapping and private key from
`GitHub access <./github-auth.rst#github-app>`__.

.. tabs::
   :group: command-shell
   :label: Command shell

   PowerShell
   ~~~~~~~~~~

   On Windows, run PowerShell as Administrator. Set these paths in each new
   session. Write UTF-8 without a BOM:

   .. code-block:: powershell

      $installRoot = "$env:ProgramFiles\mirum"
      $dataRoot = "$env:ProgramData\mirum"
      $config = @{
          instanceId = 'build-01'
          spaces = @(@{ id = 'build'; type = 'host'; user = 'mirum-build' })
          slots = @(@{ id = 'workers'; space = 'build'; type = 'pgroup'; ephemeral = $true; quota = @{ cpu = 1; memory = '1GiB' } })
          directories = @{
              runtime = "$installRoot\lib\mirum"
              logs = "$dataRoot\logs"
          }
          forges = @(
              @{
                  id = 'mirum-builds'
                  slot = 'workers'
                  type = 'github'
                  url = 'https://github.com/YOUR-OWNER/YOUR-REPO'
                  pat = @{ type = 'file'; value = "$dataRoot\secrets\github-token" }
              }
          )
      } | ConvertTo-Json -Depth 10
      [IO.File]::WriteAllText("$dataRoot\mirum.json", $config + "`n", (New-Object Text.UTF8Encoding($false)))

      Copy-Item C:\path\to\github-token -Destination "$dataRoot\secrets\github-token"
      icacls "$dataRoot\secrets\github-token" /reset

   POSIX shell
   ~~~~~~~~~~~

   On macOS or Linux:

   .. code-block:: sh

      case $(uname -s) in Darwin) config_dir=/usr/local/etc/mirum; log_dir=/Library/Logs/mirum ;; Linux) config_dir=/etc/mirum; log_dir=/var/log/mirum ;; esac

      sudo tee "$config_dir/mirum.json" > /dev/null <<EOF
      {
        "instanceId": "build-01",
        "spaces": [{"id": "build", "type": "host", "user": "mirum-build"}],
        "slots": [{"id": "workers", "space": "build", "type": "pgroup", "ephemeral": true, "quota": {"cpu": 1, "memory": "1GiB"}}],
        "directories": {
          "runtime": "/usr/local/lib/mirum",
          "logs": "$log_dir"
        },
        "forges": [{
          "id": "mirum-builds",
          "slot": "workers",
          "type": "github",
          "url": "https://github.com/YOUR-OWNER/YOUR-REPO",
          "pat": {"type": "file", "value": "$config_dir/secrets/github-token"}
        }]
      }
      EOF
      sudo chown root:mirum "$config_dir/mirum.json"
      sudo chmod 0640 "$config_dir/mirum.json"
      sudo install -m 0640 -o root -g mirum /path/to/github-token "$config_dir/secrets/github-token"

Choose quotas appropriate for your host and builds. See the
`configuration reference <../configuration.rst>`__ for other fields and defaults.

Start the service and check its status using the
`commands for your service manager <./operation.rst#service-management>`__.
Next: `configure a workflow and run a first build <./workflows.rst>`__.
