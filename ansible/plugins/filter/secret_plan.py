# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Resolve logical references using results of explicit secret role calls."""

from collections.abc import Mapping

from ansible.errors import AnsibleFilterError


def secret_plan(config, results):
    if not isinstance(config, Mapping):
        raise AnsibleFilterError("mirum_config must be a mapping")
    if not isinstance(results, Mapping):
        raise AnsibleFilterError("mirum_secret_results must be a mapping")
    changed = False

    def resolve(node):
        nonlocal changed
        if isinstance(node, Mapping):
            if "secret" in node:
                if set(node) != {"secret"} or not isinstance(node["secret"], str):
                    raise AnsibleFilterError(
                        "A secret reference must contain only secret: name"
                    )
                name = node["secret"]
                if name not in results:
                    raise AnsibleFilterError(
                        f"Secret {name!r} has no result; call dimidiumlabs.mirum.secret first"
                    )
                result = results[name]
                if not isinstance(result, Mapping) or result.get("state") != "present":
                    raise AnsibleFilterError(
                        f"Referenced secret {name!r} must be present"
                    )
                if not isinstance(result.get("source"), Mapping):
                    raise AnsibleFilterError(f"Secret {name!r} has no source binding")
                changed = changed or bool(result.get("changed", False))
                return dict(result["source"])
            return {key: resolve(value) for key, value in node.items()}
        if isinstance(node, list):
            return [resolve(value) for value in node]
        return node

    resolved = resolve(config)
    return {"config": resolved, "changed": changed}


class FilterModule:
    def filters(self):
        return {"secret_plan": secret_plan}
