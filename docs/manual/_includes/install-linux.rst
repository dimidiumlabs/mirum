The preinstall hook prepares the account and directories and stops an existing
systemd/OpenRC service.

.. code-block:: sh

   sudo ./controller/scripts/preinstall.sh
   sudo install -d -m 0755 -o root -g root /usr/local/bin /usr/local/lib/mirum
   sudo install -m 0755 -o root -g root controller/mirum controller/mirum-daemon monitor/monitor/mirum-monitor \
       provider-github/queue/mirum-github-queue provider-github/worker/mirum-github-worker /usr/local/bin/
   sudo cp -R provider-github/worker/. /usr/local/lib/mirum/
   sudo rm /usr/local/lib/mirum/mirum-github-worker
   sudo chown -R root:root /usr/local/lib/mirum
   sudo chmod -R u=rwX,go=rX /usr/local/lib/mirum
