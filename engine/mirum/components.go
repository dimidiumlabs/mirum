// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"dimidiumlabs.io/mirum/engine/internal/component"
	"dimidiumlabs.io/mirum/internal/config"
	"github.com/spf13/cobra"
)

type componentsOptions struct {
	config     string
	archives   string
	mirror     string
	signingKey string
	json       bool
	os, arch   string
	abis       []string
}

// settings reads the components section of the daemon configuration. Without
// --config, a missing configuration leaves every setting at its default.
func (o *componentsOptions) settings() (component.Settings, error) {
	path := o.config
	if path == "" {
		path = filepath.Join(component.ConfigDir(), "daemon.json")
		for _, name := range []string{"daemon.json", "daemon.yml", "daemon.yaml"} {
			candidate := filepath.Join(component.ConfigDir(), name)
			if _, err := os.Stat(candidate); err == nil {
				path = candidate
				break
			}
		}
	}
	var document struct {
		Components component.Settings `json:"components"`
	}
	if err := config.LoadSection(path, &document); err != nil && (o.config != "" || !errors.Is(err, os.ErrNotExist)) {
		return component.Settings{}, err
	}
	settings := document.Components.Resolve(path)
	if o.mirror != "" {
		settings.Mirror = o.mirror
	}
	if o.signingKey != "" {
		settings.SigningKey = o.signingKey
	}
	return settings, nil
}

// matches applies the platform and component filters of install and remove.
func (o *componentsOptions) matches(identity component.Identity, slugs []string) bool {
	return identity.OS == o.os && identity.Arch == o.arch &&
		(len(o.abis) == 0 || slices.Contains(o.abis, identity.ABI)) &&
		(len(slugs) == 0 || slices.Contains(slugs, identity.Slug()))
}

type componentStatus struct {
	component.Entry
	Status string `json:"status"`
}

func (o *componentsOptions) report(w io.Writer, changed bool, components []componentStatus) error {
	if o.json {
		if components == nil {
			components = []componentStatus{}
		}
		data, err := json.Marshal(struct {
			Changed    bool              `json:"changed"`
			Components []componentStatus `json:"components"`
		}{changed, components}, jsontext.WithIndent("  "))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", data)
		return err
	}
	for _, c := range components {
		if _, err := fmt.Fprintf(w, "%-10s %s %s\n", c.Status, c.Identity, c.Archive); err != nil {
			return err
		}
	}
	return nil
}

// removeUnused deletes archives that no record references any more.
func removeUnused(file *component.File, candidates []string) error {
	used := make(map[string]bool, len(file.Components))
	for _, entry := range file.Components {
		used[file.ArchivePath(entry)] = true
	}
	var errs []error
	for _, path := range candidates {
		if !used[path] {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

type selectedArtifact struct {
	component.Artifact
	release *component.Release
}

func (o *componentsOptions) selectArtifacts(cmd *cobra.Command, source component.Source, key string, specs []string) ([]selectedArtifact, error) {
	if len(specs) == 0 {
		specs = []string{"monitor"}
	}
	const product = "mirum"
	releases := make(map[string]*component.Release)
	var selected []selectedArtifact
	seen := make(map[string]bool)
	for _, spec := range specs {
		slug, selector, explicit := strings.Cut(spec, "@")
		if seen[slug] {
			return nil, fmt.Errorf("duplicate component %q", slug)
		}
		seen[slug] = true
		if slug != "monitor" && !strings.HasPrefix(slug, "driver-") {
			return nil, fmt.Errorf("invalid component %q", spec)
		}
		if !explicit {
			selector = "stable"
		}
		release := releases[selector]
		if release == nil {
			version, err := component.ResolveVersion(cmd.Context(), source, product, selector)
			if err != nil {
				return nil, err
			}
			release = releases[version]
			if release == nil {
				release, err = component.FetchRelease(cmd.Context(), source, product, version, key, time.Now())
				if err != nil {
					return nil, err
				}
				releases[version] = release
			}
			releases[selector] = release
		}
		before := len(selected)
		for _, artifact := range release.Artifacts {
			if artifact.Identity().Installable() && o.matches(artifact.Identity(), []string{slug}) {
				selected = append(selected, selectedArtifact{artifact, release})
			}
		}
		if len(selected) == before {
			return nil, fmt.Errorf("%s %s publishes no %s for %s/%s", product, release.Version, slug, o.os, o.arch)
		}
	}
	return selected, nil
}

func newComponentsCommand() *cobra.Command {
	o := &componentsOptions{}
	root := &cobra.Command{
		Use:   "components",
		Short: "Install and verify component archives",
		Long: "Manage the monitor and driver archives that the daemon starts.\n" +
			"The daemon reads the components file at startup; restart it after changes.",
	}
	root.PersistentFlags().StringVar(&o.config, "config", "", "Daemon configuration (default: daemon.json in "+component.ConfigDir()+")")
	root.PersistentFlags().BoolVar(&o.json, "json", false, "Print the result as JSON")
	platform := func(cmd *cobra.Command) {
		cmd.Flags().StringVar(&o.os, "os", "", "Target operating system: linux, darwin or windows")
		cmd.Flags().StringVar(&o.arch, "arch", "", "Target architecture: amd64 or arm64")
		cmd.Flags().StringSliceVar(&o.abis, "abi", nil, "Target ABIs (default: all published for the platform)")
		cmd.MarkFlagRequired("os")
		cmd.MarkFlagRequired("arch")
	}

	install := &cobra.Command{
		Use:   "install --os OS --arch ARCH [COMPONENT...]",
		Short: "Download, verify and record components",
		Long: "Install the monitor and drivers from the latest compatible stable release.\n" +
			"With no arguments, install only the monitor. Append @dev or an exact\n" +
			"version to any component, for example monitor@dev or driver-github@0.6.0.",
		RunE: func(cmd *cobra.Command, slugs []string) error {
			settings, err := o.settings()
			if err != nil {
				return err
			}
			if o.archives, err = filepath.Abs(o.archives); err != nil {
				return err
			}
			source, err := component.NewSource(settings.Mirror, "mirum/"+config.Version)
			if err != nil {
				return err
			}
			selected, err := o.selectArtifacts(cmd, source, settings.SigningKey, slugs)
			if err != nil {
				return err
			}
			file, err := component.Load(settings.File, true)
			if err != nil {
				return err
			}
			var replaced []string
			var result []componentStatus
			changed := false
			for _, artifact := range selected {
				entry := component.Entry{Identity: artifact.Identity(), SHA256: artifact.SHA256,
					Archive: filepath.Join(o.archives, artifact.Filename)}
				status := "unchanged"
				if !slices.Contains(file.Components, entry) {
					status = "installed"
				} else if _, err := component.Check(entry.Archive, entry, artifact.release); err != nil {
					status = "repaired"
				}
				if status != "unchanged" {
					path, err := artifact.release.Download(cmd.Context(), source, artifact.Artifact, o.archives)
					if err != nil {
						return err
					}
					if _, err := component.Check(path, entry, artifact.release); err != nil {
						return err
					}
					for _, old := range file.Components {
						if old.Identity == entry.Identity {
							replaced = append(replaced, file.ArchivePath(old))
						}
					}
					file.Put(entry)
					changed = true
				}
				result = append(result, componentStatus{entry, status})
			}
			if changed {
				if err := file.Save(); err != nil {
					return err
				}
				if err := removeUnused(file, replaced); err != nil {
					return err
				}
			}
			return o.report(cmd.OutOrStdout(), changed, result)
		},
	}
	platform(install)
	install.Flags().StringVar(&o.archives, "archives", filepath.Join(component.StateDir(), "archives"), "Directory for downloaded archives")
	install.Flags().StringVar(&o.mirror, "mirror", "", "Mirror URL or absolute directory (default: the configured mirror)")
	install.Flags().StringVar(&o.signingKey, "signing-key", "", "Fingerprint of the release signing key (default: the configured key)")

	list := &cobra.Command{
		Use:   "list",
		Short: "Show recorded components",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := o.settings()
			if err != nil {
				return err
			}
			file, err := component.Load(settings.File, true)
			if err != nil {
				return err
			}
			var result []componentStatus
			for _, entry := range file.Components {
				result = append(result, componentStatus{entry, "recorded"})
			}
			return o.report(cmd.OutOrStdout(), false, result)
		},
	}

	verify := &cobra.Command{
		Use:   "verify",
		Short: "Verify recorded archives as the daemon does at startup",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			settings, err := o.settings()
			if err != nil {
				return err
			}
			file, err := component.Load(settings.File, false)
			if err != nil {
				return err
			}
			var result []componentStatus
			var errs []error
			for _, entry := range file.Components {
				status := "verified"
				if _, err := component.Check(file.ArchivePath(entry), entry, nil); err != nil {
					status = "failed"
					errs = append(errs, err)
				}
				result = append(result, componentStatus{entry, status})
			}
			if err := o.report(cmd.OutOrStdout(), false, result); err != nil {
				return err
			}
			return errors.Join(errs...)
		},
	}

	remove := &cobra.Command{
		Use:   "remove --os OS --arch ARCH [COMPONENT...]",
		Short: "Forget components and delete their archives",
		RunE: func(cmd *cobra.Command, slugs []string) error {
			settings, err := o.settings()
			if err != nil {
				return err
			}
			file, err := component.Load(settings.File, true)
			if err != nil {
				return err
			}
			var removed []string
			var result []componentStatus
			kept := file.Components[:0]
			for _, entry := range file.Components {
				if o.matches(entry.Identity, slugs) {
					removed = append(removed, file.ArchivePath(entry))
					result = append(result, componentStatus{entry, "removed"})
				} else {
					kept = append(kept, entry)
				}
			}
			file.Components = kept
			if len(result) > 0 {
				if err := file.Save(); err != nil {
					return err
				}
				if err := removeUnused(file, removed); err != nil {
					return err
				}
			}
			return o.report(cmd.OutOrStdout(), len(result) > 0, result)
		},
	}
	platform(remove)

	root.AddCommand(install, list, verify, remove)
	return root
}
