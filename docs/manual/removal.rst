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
       - role: dimidiumlabs.hrc.service
         vars:
           hrc_state: absent
           hrc_remove_data: false

``hrc_remove_data: true`` also removes ``hrc.json``, state and logs at default
paths; the default is ``false``. Custom paths, native dependency packages,
secrets and identities are retained. Delete a secret explicitly with
``dimidiumlabs.hrc.secret``, ``hrc_secret_name`` and ``hrc_secret_state: absent``.
After stopping jobs, delete a space account with ``dimidiumlabs.hrc.identity``,
``hrc_identity_name`` and ``hrc_identity_state: absent``; its home/profile stays
unless ``hrc_identity_remove_home: true``. The Unix daemon account is retained.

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

      Stop-Service hrc
      sc.exe delete hrc

   macOS
   ~~~~~

   .. code-block:: sh

      sudo launchctl bootout system/io.dimidiumlabs.hrc
      sudo launchctl disable system/io.dimidiumlabs.hrc

   Omit ``bootout`` if the service is already unloaded.

   Linux / Systemd
   ~~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo systemctl disable --now hrc.service

   After deleting the unit, run ``sudo systemctl daemon-reload``.

   Linux / OpenRC
   ~~~~~~~~~~~~~~

   .. code-block:: sh

      sudo rc-service hrc stop
      sudo rc-update del hrc default

   Also remove the service from any other runlevels where it was enabled.
