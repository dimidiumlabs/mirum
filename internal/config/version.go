// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package config

// Protocol is the compatibility version shared by the engine, monitor and drivers.
const Protocol = 1

// Version holds the build version injected by the linker.
var Version = "0.0.0-dev.0+unknown"

// Commit holds the source revision injected by the linker.
var Commit = "unknown"

// Mirror is the default component mirror injected by the linker.
var Mirror = ""

// SigningKey is the fingerprint of the release signing key injected by the linker.
var SigningKey = ""
