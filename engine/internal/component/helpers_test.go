// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package component_test

import (
	"testing"

	"dimidiumlabs.io/mirum/engine/internal/component"
	ct "dimidiumlabs.io/mirum/engine/internal/component/componenttest"
)

const testVersion = "1.2.3"

var testDriver = component.Identity{Kind: "driver", Name: "github", OS: "linux", Arch: "amd64", ABI: "gnu"}

func driverEntries(t *testing.T) []ct.Entry {
	t.Helper()
	return []ct.Entry{
		ct.Dir("./"),
		ct.File("./manifest.json", ct.Manifest(t, testDriver, testVersion, map[string][]string{
			"queue":  {"queue/mirum-github-queue"},
			"worker": {"worker/mirum-github-worker"},
		}), 0644),
		ct.Dir("./queue/"),
		ct.File("./queue/mirum-github-queue", "queue", 0755),
		ct.Dir("./worker/"),
		ct.File("./worker/mirum-github-worker", "worker", 04755),
		ct.File("./worker/externals/data", "data", 0600),
		ct.Symlink("./worker/externals/link", "data"),
	}
}
