# HRC Ansible collection

Manage Hosted Runner Controller with the `dimidiumlabs.hrc.service` role on
Linux, macOS and Windows. Create each space account with an explicit
`dimidiumlabs.hrc.identity` call, or use existing externally managed accounts.
The service role installs native runtime dependencies and grants Windows
service privileges and execution access; it does not create space accounts.
Explicitly call `dimidiumlabs.hrc.secret` once per
credential before the service role, which resolves logical references from the
published source bindings and tracks their change results.
See the
[installation guide][installation] for requirements, configuration and examples.

[installation]: https://dimidiumlabs.io/hrc/doc/@VERSION@/manual/installation.html#ansible-collection
