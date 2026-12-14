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

func driverEntries(t *testing.T, extra ...ct.Entry) []ct.Entry {
	t.Helper()
	worker := []ct.Entry{
		ct.File("./main", "worker", 04755),
		ct.File("./externals/data", "data", 0600),
		ct.Symlink("./externals/link", "data"),
	}
	return []ct.Entry{
		ct.Dir("./"),
		ct.File("./manifest.json", ct.Manifest(t, testDriver, testVersion, map[string][]string{
			"queue":  {"main"},
			"worker": {"main"},
		}), 0644),
		ct.Part(t, "queue", ct.File("./main", "queue", 0755)),
		ct.Part(t, "worker", append(worker, extra...)...),
	}
}
