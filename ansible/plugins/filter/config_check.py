# SPDX-FileCopyrightText: 2026 Nikolay Govorov
# SPDX-License-Identifier: BSD-3-Clause

"""Expose only the validator's explicitly safe identity diagnostics."""

import json


GENERIC_ERROR = (
    "Mirum configuration validation or installation failed. "
    "Detailed output is hidden because it may contain secrets."
)


def config_check_message(stdout):
    try:
        diagnostic = json.loads(stdout)
    except (TypeError, ValueError):
        return GENERIC_ERROR
    if (
        not isinstance(diagnostic, dict)
        or set(diagnostic) != {"kind", "message"}
        or diagnostic["kind"] != "space_identity"
        or not isinstance(diagnostic["message"], str)
        or not diagnostic["message"]
    ):
        return GENERIC_ERROR
    return diagnostic["message"]


class FilterModule:
    def filters(self):
        return {"config_check_message": config_check_message}
