The preinstall hook prepares the account and directories and stops an existing
systemd/OpenRC service.

.. code-block:: sh

   sudo ./controller/scripts/preinstall.sh
   sudo install -d -m 0755 -o root -g root /usr/local/bin
   sudo install -m 0755 -o root -g root controller/mirum controller/mirum-daemon /usr/local/bin/
   sudo /usr/local/bin/mirum components install --os linux --arch "$arch" --abi gnu,any

The daemon runs one ABI of each component: ``--abi gnu,any`` selects the glibc
builds and the platform-independent monitor.
