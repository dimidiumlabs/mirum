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

The ``dimidiumlabs.hrc`` collection provides the ``service`` role for installation,
configuration, removal and process state, ``identity`` for one space account
per call, and ``secret`` for one credential per call. Identity and secret roles
are explicit: the service role never invokes them.
Each collection archive pins the filenames and SHA-256 hashes of one hrc
release's binaries. On the Ansible controller (Linux or macOS), use a fresh
working directory with ``curl`` installed to download and install the collection
for this version of hrc:

.. code-block:: sh

   release="https://pkg.dimidiumlabs.io/hrc/builds/@HRC_VERSION@"
   archive="ansible-collection-@HRC_VERSION@.tar.gz"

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
The service role installs Linux native Worker dependencies and configures
Windows service privileges and space execution access. Build tools, Docker,
OS updates, and SSH configuration remain operator policy.

On Linux, automatic service management supports systemd and OpenRC. With any
other init system, use ``hrc_state: present`` or ``absent``: the role
manages files without a service definition or process management. Explicit
``started`` or ``stopped`` states fail before changes. Stop hrc yourself before
updates or removal, and arrange its startup and supervision separately.

Configure and deploy
~~~~~~~~~~~~~~~~~~~~

For a Linux host using a PAT, save this as ``hrc.yml`` and replace the repository
URL. Prepare the token using `GitHub access <./github-auth.rst>`__.

.. code-block:: yaml

   - hosts: all
     become: true
     vars_prompt:
       - name: github_token
         prompt: GitHub PAT
         private: true
     roles:
       - role: dimidiumlabs.hrc.identity
         vars:
           hrc_identity_name: hrc-build
       - role: dimidiumlabs.hrc.secret
         vars:
           hrc_secret_name: github-token
           hrc_secret_value: "{{ github_token }}"
       - role: dimidiumlabs.hrc.service
         vars:
           hrc_config:
             instanceId: build-01
             spaces:
               - id: build
                 type: host
                 user: hrc-build
             slots:
               - id: workers
                 space: build
                 type: pgroup
                 quota: { cpu: 1, memory: 1GiB }
                 ephemeral: true
             forges:
               - id: hrc-builds
                 slot: workers
                 type: github
                 url: https://github.com/YOUR-OWNER/YOUR-REPO
                 pat: { secret: github-token }

Run it with your host and SSH user (keep the comma after the hostname):

.. code-block:: sh

   ansible-playbook -i 'YOUR-HOST,' -u YOUR-SSH-USER --ask-become-pass hrc.yml

The prompt reads the PAT without storing it in the playbook. Call identity and
secret before service; externally managed accounts need no identity call.
The service resolves ``{secret: github-token}`` from the secret role result
and restarts for changes. For unattended use, supply values through Vault.

The same logical reference works on macOS and Windows. On Windows, connect as
an administrator and omit ``become`` and ``--ask-become-pass``. Configure the
Ansible connection for the host's SSH/PowerShell or WinRM transport.
For GitHub App authentication, substitute the ``app`` mapping and private key
described in `GitHub access <./github-auth.rst#github-app>`__.
Choose a distinct host ID and quotas appropriate for each machine.

Service defaults to ``hrc_state: started`` and ``hrc_autostart: true``. Use ``present`` to preserve process state (new
installs stay stopped), ``stopped`` to leave it stopped, or ``absent`` to remove.
Changes restart only when the service should run, cancelling jobs and cleaning
workspaces. ``--check`` skips configuration if installation is needed.

See `Ansible variables <../configuration.rst#ansible-variables>`__ for overrides,
deletion and vendored binaries. On Windows, ``hrcd.exe`` runs directly as a native
Windows service; no service wrapper is required.

Default target paths:

.. list-table::
   :header-rows: 1

   * - OS
     - Config/secrets parent
     - State
     - Logs
   * - Linux
     - ``/etc/hrc``
     - ``/var/lib/hrc``
     - ``/var/log/hrc``
   * - macOS
     - ``/usr/local/etc/hrc``
     - ``/usr/local/var/hrc``
     - ``/Library/Logs/hrc``
   * - Windows
     - ``C:\ProgramData\hrc``
     - ``C:\ProgramData\hrc\state``
     - ``C:\ProgramData\hrc\logs``


The host is now ready for `its first workflow <./workflows.rst>`__.
For later changes, see `Operation <./operation.rst>`__.

Manual installation
-------------------

Use a fresh working directory and the same shell session. Download and verify
the archive, install its files, then configure and start the service below.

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

      $release = "https://pkg.dimidiumlabs.io/hrc/builds/@HRC_VERSION@"
      $archive = "hrc-$arch-windows-@HRC_VERSION@.tar.gz"
      Invoke-WebRequest "$release/SHASUMS256" -OutFile SHASUMS256
      Invoke-WebRequest "$release/$archive" -OutFile $archive
      Get-FileHash $archive -Algorithm SHA256

   Compare the hash with the archive's entry in ``SHASUMS256`` before continuing.

   macOS
   ~~~~~

   Requires ``curl``:

   .. code-block:: sh

      case $(uname -m) in x86_64) arch=amd64 ;; arm64) arch=arm64 ;; esac
      release="https://pkg.dimidiumlabs.io/hrc/builds/@HRC_VERSION@"
      archive="hrc-$arch-darwin-@HRC_VERSION@.tar.gz"
      curl -fLO "$release/$archive" -O "$release/SHASUMS256"
      shasum -a 256 -c --ignore-missing SHASUMS256

   Linux
   ~~~~~

   Requires ``curl``:

   .. code-block:: sh

      case $(uname -m) in x86_64) arch=amd64 ;; aarch64|arm64) arch=arm64 ;; esac
      release="https://pkg.dimidiumlabs.io/hrc/builds/@HRC_VERSION@"
      archive="hrc-$arch-linux-@HRC_VERSION@.tar.gz"
      curl -fLO "$release/$archive" -O "$release/SHASUMS256"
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
the archive's checksum against the signed ``SHASUMS256``.

**Optional: verify build provenance**

With `GitHub CLI <https://cli.github.com/>`__, in either shell:

.. code-block:: sh

   gh attestation verify "$archive" -R dimidiumlabs/mirum


**Extract the archive**

.. tabs::
   :group: command-shell
   :label: Command shell

   PowerShell
   ~~~~~~~~~~

   .. code-block:: powershell

      New-Item -ItemType Directory hrc-install
      Set-Location hrc-install
      tar -xzf "..\$archive"

   POSIX shell
   ~~~~~~~~~~~

   .. code-block:: sh

      mkdir hrc-install
      cd hrc-install
      tar -xzf "../$archive"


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

      $installRoot = "$env:ProgramFiles\hrc"
      $dataRoot = "$env:ProgramData\hrc"

   Create directories on the first installation:

   .. code-block:: powershell

      New-Item -ItemType Directory -Path $installRoot, "$installRoot\lib", $dataRoot, "$dataRoot\secrets", "$dataRoot\state", "$dataRoot\logs" | Out-Null

   Copy the program files:

   .. code-block:: powershell

      Copy-Item .\hrcd.exe, .\hrcm.exe, .\hrcp-github-queue.exe, .\hrcp-github-worker.exe -Destination $installRoot -Force
      Copy-Item .\runner -Destination "$installRoot\lib\hrc" -Recurse

   Register the native service on the first installation only:

   .. code-block:: powershell

      $serviceCommand = '"{0}\hrcd.exe" -config "{1}\hrc.json"' -f $installRoot, $dataRoot
      New-Service -Name hrc -BinaryPathName $serviceCommand -DisplayName hrc -Description 'Hosted Runner Controller' -StartupType Manual
      sc.exe config hrc obj= 'NT SERVICE\hrc'
      sc.exe failure hrc reset= 86400 actions= restart/10000
      sc.exe failureflag hrc 1
      sc.exe preshutdown hrc 60000

   Use absolute paths in the service configuration: unlike a console launch,
   the service inherits SCM's working directory. Stop and system pre-shutdown
   requests cancel active jobs and allow up to 60 seconds for cleanup.

   The service and queues use the virtual account ``NT SERVICE\hrc``;
   spaces use the existing accounts named by ``spaces[].user``, which need
   read/execute access to the installation. SYSTEM and Administrators retain
   full access.

   .. code-block:: powershell

      icacls $installRoot /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\hrc:(OI)(CI)RX'
      icacls $dataRoot /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\hrc:(OI)(CI)RX'
      icacls "$dataRoot\state" /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\hrc:(OI)(CI)M'
      icacls "$dataRoot\logs" /inheritance:r /grant:r '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' 'NT SERVICE\hrc:(OI)(CI)M'

   macOS
   ~~~~~

   The preinstall hook prepares the account and directories and unloads an
   existing launchd service.

   .. code-block:: sh

      sudo ./scripts/preinstall.sh
      sudo install -d -m 0755 -o root -g wheel /usr/local/bin /usr/local/lib/hrc
      sudo install -m 0755 -o root -g wheel hrcd hrcm hrcp-github-queue hrcp-github-worker /usr/local/bin/
      sudo cp -R runner/. /usr/local/lib/hrc/
      sudo chown -R root:wheel /usr/local/lib/hrc
      sudo chmod -R u=rwX,go=rX /usr/local/lib/hrc
      sudo install -m 0644 -o root -g wheel services/io.dimidiumlabs.hrc.plist /Library/LaunchDaemons/io.dimidiumlabs.hrc.plist
      sudo plutil -lint /Library/LaunchDaemons/io.dimidiumlabs.hrc.plist

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   .. include:: _includes/install-linux.rst

   .. code-block:: sh

      sudo install -m 0644 -o root -g root services/hrc.systemd /etc/systemd/system/hrc.service
      sudo systemctl daemon-reload

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   .. include:: _includes/install-linux.rst

   .. code-block:: sh

      sudo install -m 0755 -o root -g root services/hrc.alpine /etc/init.d/hrc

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

      $installRoot = "$env:ProgramFiles\hrc"
      $dataRoot = "$env:ProgramData\hrc"
      $config = @{
          instanceId = 'build-01'
          spaces = @(@{ id = 'build'; type = 'host'; user = 'hrc-build' })
          slots = @(@{ id = 'workers'; space = 'build'; type = 'pgroup'; ephemeral = $true; quota = @{ cpu = 1; memory = '1GiB' } })
          directories = @{
              runtime = "$installRoot\lib\hrc"
              logs = "$dataRoot\logs"
          }
          forges = @(
              @{
                  id = 'hrc-builds'
                  slot = 'workers'
                  type = 'github'
                  url = 'https://github.com/YOUR-OWNER/YOUR-REPO'
                  pat = @{ type = 'file'; value = "$dataRoot\secrets\github-token" }
              }
          )
      } | ConvertTo-Json -Depth 10
      [IO.File]::WriteAllText("$dataRoot\hrc.json", $config + "`n", (New-Object Text.UTF8Encoding($false)))

      Copy-Item C:\path\to\github-token -Destination "$dataRoot\secrets\github-token"
      icacls "$dataRoot\secrets\github-token" /reset

   POSIX shell
   ~~~~~~~~~~~

   On macOS or Linux:

   .. code-block:: sh

      case $(uname -s) in Darwin) config_dir=/usr/local/etc/hrc; log_dir=/Library/Logs/hrc ;; Linux) config_dir=/etc/hrc; log_dir=/var/log/hrc ;; esac

      sudo tee "$config_dir/hrc.json" > /dev/null <<EOF
      {
        "instanceId": "build-01",
        "spaces": [{"id": "build", "type": "host", "user": "hrc-build"}],
        "slots": [{"id": "workers", "space": "build", "type": "pgroup", "ephemeral": true, "quota": {"cpu": 1, "memory": "1GiB"}}],
        "directories": {
          "runtime": "/usr/local/lib/hrc",
          "logs": "$log_dir"
        },
        "forges": [{
          "id": "hrc-builds",
          "slot": "workers",
          "type": "github",
          "url": "https://github.com/YOUR-OWNER/YOUR-REPO",
          "pat": {"type": "file", "value": "$config_dir/secrets/github-token"}
        }]
      }
      EOF
      sudo chown root:hrc "$config_dir/hrc.json"
      sudo chmod 0640 "$config_dir/hrc.json"
      sudo install -m 0640 -o root -g hrc /path/to/github-token "$config_dir/secrets/github-token"

Choose quotas appropriate for your host and builds. See the
`configuration reference <../configuration.rst>`__ for other fields and defaults.

Start the service and check its status using the
`commands for your service manager <./operation.rst#service-management>`__.
Next: `configure a workflow and run a first build <./workflows.rst>`__.
