# dimidiumlabs.mirum.config

Apply a daemon configuration after the package, space accounts and secrets
are ready. Supply the complete configuration as a mapping. The role checks it
with the installed daemon before applying it.

```yaml
- role: dimidiumlabs.mirum.config
  vars:
    mirum_config: "{{ build_host_config }}"
    mirum_config_state: started
    mirum_autostart: true
```

Use `mirum_config_state: stopped` to stop the service. Set `mirum_autostart`
independently to control startup at boot. Service management requires systemd,
OpenRC, launchd or Windows SCM.
