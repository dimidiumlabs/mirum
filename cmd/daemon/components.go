// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os/user"
	"path/filepath"
	goruntime "runtime"
	"strconv"

	"dimidiumlabs.io/mirum/internal/component"
	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/provider"
)

// installedComponent is a record whose archive matched it at startup.
type installedComponent struct {
	component.Entry
	archive  string
	manifest *component.Manifest
}

// verifyComponents checks every recorded archive against its record and the
// daemon version, and that the configuration finds every component it needs.
// The file may be absent only when nothing needs components.
func verifyComponents(cfg *Config, path string) ([]installedComponent, error) {
	file, err := component.Load(path, len(cfg.Spaces) == 0 && len(cfg.Forges) == 0)
	if err != nil {
		return nil, err
	}
	installed := make([]installedComponent, 0, len(file.Components))
	for _, entry := range file.Components {
		archive := file.ArchivePath(entry)
		manifest, err := component.Check(archive, entry, mirumconfig.Version)
		if err != nil {
			return nil, err
		}
		installed = append(installed, installedComponent{Entry: entry, archive: archive, manifest: manifest})
	}
	if _, _, err := selectComponents(cfg, installed); err != nil {
		return nil, err
	}
	return installed, nil
}

// selectComponents finds the monitor for host spaces and the provider of each
// configured forge type among the components recorded for this host.
func selectComponents(cfg *Config, installed []installedComponent) (*installedComponent, map[string]*installedComponent, error) {
	var monitor *installedComponent
	if len(cfg.Spaces) > 0 {
		var err error
		if monitor, err = forHost(installed, "monitor", "monitor"); err != nil {
			return nil, nil, err
		}
	}
	providers := make(map[string]*installedComponent)
	for _, forge := range cfg.Forges {
		name := forge.Base().Type
		if providers[name] != nil {
			continue
		}
		c, err := forHost(installed, "provider", name)
		if err != nil {
			return nil, nil, fmt.Errorf("forge %q: %w", forge.Base().ID, err)
		}
		providers[name] = c
	}
	return monitor, providers, nil
}

// hostComponents are the commands of the components that run on this host.
type hostComponents struct {
	// monitor starts mirum-monitor for host spaces.
	monitor []string
	// providers holds the worker process configuration for host spaces.
	providers map[string][]byte
	// queues holds the queue command of each provider.
	queues map[string][]string
}

// forHost finds the single record of a component for this host's platform.
func forHost(installed []installedComponent, kind, name string) (*installedComponent, error) {
	var found *installedComponent
	for i := range installed {
		c := &installed[i]
		if c.Kind != kind || c.Name != name || c.OS != goruntime.GOOS || c.Arch != goruntime.GOARCH {
			continue
		}
		if found != nil {
			return nil, fmt.Errorf("components file lists %s and %s: ABI selection is not supported yet", found.Identity, c.Identity)
		}
		found = c
	}
	if found == nil {
		slug := component.Identity{Kind: kind, Name: name}.Slug()
		return nil, fmt.Errorf("components file lists no %s for %s/%s", slug, goruntime.GOOS, goruntime.GOARCH)
	}
	return found, nil
}

// command makes a part command absolute under the directory it was unpacked to.
func command(dir string, c *installedComponent, part string) ([]string, error) {
	spec, ok := c.manifest.Parts[part]
	if !ok {
		return nil, fmt.Errorf("%s has no %s part", c.Identity, part)
	}
	return append([]string{filepath.Join(dir, filepath.FromSlash(spec.Command[0]))}, spec.Command[1:]...), nil
}

// prepareComponents unpacks what runs on this host under state: queue/ into a
// directory only the mirum group may read, and monitor/ and worker/ for host
// spaces into directories every space account may read. The daemon owns both,
// so it never writes into a directory owned by a space account. Directories no
// longer referenced are removed.
func prepareComponents(cfg *Config, installed []installedComponent, state string, queueGID int) (*hostComponents, error) {
	host := &hostComponents{providers: make(map[string][]byte), queues: make(map[string][]string)}
	monitor, providers, err := selectComponents(cfg, installed)
	if err != nil {
		return nil, err
	}
	queues, spaces := filepath.Join(state, "queue"), filepath.Join(state, "unpacked")
	keepQueues, keepSpaces := make(map[string]bool), make(map[string]bool)
	if monitor != nil {
		dir, err := component.Extract(monitor.archive, monitor.SHA256, spaces, []string{"monitor"}, 0755, -1)
		if err != nil {
			return nil, err
		}
		keepSpaces[monitor.SHA256] = true
		if host.monitor, err = command(dir, monitor, "monitor"); err != nil {
			return nil, err
		}
	}
	for name, c := range providers {
		dir, err := component.Extract(c.archive, c.SHA256, queues, []string{"queue"}, 0750, queueGID)
		if err != nil {
			return nil, err
		}
		keepQueues[c.SHA256] = true
		if host.queues[name], err = command(dir, c, "queue"); err != nil {
			return nil, err
		}
		if dir, err = component.Extract(c.archive, c.SHA256, spaces, []string{"worker"}, 0755, -1); err != nil {
			return nil, err
		}
		keepSpaces[c.SHA256] = true
		worker, err := command(dir, c, "worker")
		if err != nil {
			return nil, err
		}
		// The worker finds its scripts and externals through Dir until the
		// provider runtime requirements are separated from the component.
		settings, err := json.Marshal(struct{ Dir string }{filepath.Join(dir, "worker")})
		if err != nil {
			return nil, err
		}
		if host.providers[name], err = json.Marshal(provider.ProcessConfig{Command: worker, Config: settings}); err != nil {
			return nil, err
		}
	}
	return host, errors.Join(component.Prune(queues, keepQueues), component.Prune(spaces, keepSpaces))
}

// queueGroup is the group that may read unpacked queues: the queue runs as the
// mirum account on Unix and as the daemon's own account on Windows.
func queueGroup() (int, error) {
	if goruntime.GOOS == "windows" {
		return -1, nil
	}
	group, err := user.LookupGroup("mirum")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(group.Gid)
}

// componentsPath is the components file named by the daemon configuration.
func componentsPath(cfg *Config, configPath string) string {
	return cfg.Components.Resolve(configPath).File
}
