// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"os"
	"runtime"

	"dimidiumlabs.io/mirum/internal/config"
	"github.com/spf13/cobra"
)

func newCommand() *cobra.Command {
	root := &cobra.Command{
		Use:           "mirum",
		Short:         "Interact with the Mirum controller",
		Version:       config.Version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetVersionTemplate("mirum {{.Version}}\n")
	root.CompletionOptions.DisableDefaultCmd = true
	var gnu bool
	version := &cobra.Command{
		Use:   "version",
		Short: "Show build information",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if gnu {
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "mirum %s\n", config.Version)
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(),
				"Build label: %s\n"+
					"Build target: %s/%s\n"+
					"Build SCM revision: %s\n"+
					"Go version: %s\n",
				config.Version, runtime.GOOS, runtime.GOARCH, config.Commit, runtime.Version())
			return err
		},
	}
	version.Flags().BoolVar(&gnu, "gnu", false, "Show version in GNU format")
	root.AddCommand(version, newComponentsCommand())
	return root
}

func main() {
	if err := newCommand().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
