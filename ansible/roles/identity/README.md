# dimidiumlabs.mirum.identity

Prepare one dedicated local account per call. Use the account name as the
space's `user` in `mirum_config`. The monitor clears the slot and temporary
directories under this account's home at startup.

```yaml
- role: dimidiumlabs.mirum.identity
  vars:
    mirum_identity_name: mirum-build
```

Use `mirum_identity_groups` to add group memberships. On Unix,
`mirum_identity_home` selects an absolute home directory.

Stop jobs before setting `mirum_identity_state: absent`. The home or profile
is retained unless you also set `mirum_identity_remove_home: true`.
