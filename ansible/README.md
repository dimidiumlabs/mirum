# Mirum Ansible collection

Ansible roles for managing Mirum on Linux, macOS and Windows.

- `dimidiumlabs.mirum.identity` — manage space accounts.
- `dimidiumlabs.mirum.secret` — manage credentials and publish their source bindings.
- `dimidiumlabs.mirum.package` — install, update or remove Mirum, its components
  and their runtime dependencies; changed installations remain stopped with
  automatic startup disabled.
- `dimidiumlabs.mirum.config` — prepare configuration and access, set automatic
  startup and explicitly start or stop the service.

Run `package`, then `identity` and `secret`, then `config`. Identity and secret
preparation can use the installed CLI without starting the daemon. An up-to-date
package leaves service state and startup settings unchanged.

See the [installation guide][installation] for requirements, configuration and examples.

[installation]: https://dimidiumlabs.io/mirum/doc/@VERSION@/manual/installation.html#ansible-collection
