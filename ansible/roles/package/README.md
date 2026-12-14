# dimidiumlabs.mirum.package

Install the engine pinned by this collection and its runtime dependencies.
Use `mirum_components` to select the monitor and drivers. Run this role before
preparing accounts and secrets.

```yaml
- role: dimidiumlabs.mirum.package
  vars:
    mirum_components: [monitor, driver-github]
```

After an engine installation or update, run `dimidiumlabs.mirum.config`
to configure and start the service. An unchanged installation retains its
service settings.

Set `mirum_package_state: absent` to uninstall. Set `mirum_remove_data: true`
to also remove configuration, state and logs at the default paths. Manage
accounts and secret files separately.
