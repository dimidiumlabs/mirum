Removal
=======

Removal stops active jobs. Decide which configuration, secrets, and data to
retain before deleting files. To update an existing installation instead, see
`Upgrading <./upgrading.rst>`__.

Contents
--------

- `Ansible <#ansible>`__
- `Manual removal <#manual-removal>`__

Ansible
-------

.. code-block:: yaml

   - hosts: runners
     become: true # Omit on Windows when connecting as an administrator.
     roles:
       - role: dimidiumlabs.mirum.package
         vars:
           mirum_package_state: absent
           mirum_remove_data: false

``mirum_remove_data: true`` also removes ``daemon.json``, ``components.json``,
state, including component archives, and logs at default paths; the default is ``false``. Custom paths, native dependency packages,
secrets and identities are retained. Delete a secret explicitly with
``dimidiumlabs.mirum.secret``, ``mirum_secret_name`` and ``mirum_secret_state: absent``.
After stopping jobs, delete a space account with ``dimidiumlabs.mirum.identity``,
``mirum_identity_name`` and ``mirum_identity_state: absent``; its home/profile stays
unless ``mirum_identity_remove_home: true``. The Unix daemon account is retained.

Manual removal
--------------

Before deleting installed files, stop and disable or unregister the service.
Configuration, secrets, accounts and build data can be retained.

.. tabs::
   :group: host-platform

   Windows
   ~~~~~~~

   Run PowerShell as Administrator:

   .. code-block:: powershell

      Stop-Service mirum
      sc.exe delete mirum

   macOS
   ~~~~~

   .. code-block:: sh

      sudo launchctl bootout system/io.dimidiumlabs.mirum
      sudo launchctl disable system/io.dimidiumlabs.mirum

   Omit ``bootout`` if the service is already unloaded.

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo systemctl disable --now mirum.service

   After deleting the unit, run ``sudo systemctl daemon-reload``.

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo rc-service mirum stop
      sudo rc-update del mirum default

   Also remove the service from any other runlevels where it was enabled.
