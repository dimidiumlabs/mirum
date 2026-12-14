# dimidiumlabs.mirum.secret

Manage one credential file per call. Supply the value from a protected
variable and run this role before `dimidiumlabs.mirum.config` in the same play.

```yaml
- role: dimidiumlabs.mirum.secret
  vars:
    mirum_secret_name: github-token
    mirum_secret_value: "{{ vault_github_token }}"
```

Reference the result in a GitHub forge with `pat: {secret: github-token}`.
The config role uses the file binding in `mirum_secret_results` and restarts
a running service when a referenced secret changes.

Remove references before setting `mirum_secret_state: absent` to delete the file.
