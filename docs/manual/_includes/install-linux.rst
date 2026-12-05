The preinstall hook prepares the account and directories and stops an existing
systemd/OpenRC service.

.. code-block:: sh

   sudo ./scripts/preinstall.sh
   sudo install -d -m 0755 -o root -g root /usr/local/bin /usr/local/lib/mirum
   sudo install -m 0755 -o root -g root mirum mirum-daemon mirum-monitor mirum-github-queue mirum-github-worker /usr/local/bin/
   sudo cp -R runner/. /usr/local/lib/mirum/
   sudo chown -R root:root /usr/local/lib/mirum
   sudo chmod -R u=rwX,go=rX /usr/local/lib/mirum
