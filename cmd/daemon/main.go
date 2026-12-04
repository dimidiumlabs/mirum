// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"

	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/provider"
	"dimidiumlabs.io/mirum/internal/runtime"
	"dimidiumlabs.io/mirum/internal/service"
	slotpgroup "dimidiumlabs.io/mirum/internal/slot-pgroup"
	"dimidiumlabs.io/mirum/internal/space"
	spacehost "dimidiumlabs.io/mirum/internal/space-host"
)

// ForgeConfig reads placement only. The complete original document belongs to
// the provider, including its schema, credentials, defaults and validation.
type ForgeConfig struct {
	placement mirumconfig.Provider
	raw       []byte
}

func (c *ForgeConfig) UnmarshalJSON(data []byte) error {
	if trimmed := bytes.TrimSpace(data); len(trimmed) == 0 || trimmed[0] != '{' {
		return fmt.Errorf("forge configuration must be an object")
	}
	var placement mirumconfig.Provider
	if err := json.Unmarshal(data, &placement, json.RejectUnknownMembers(false)); err != nil {
		return err
	}
	c.placement = placement
	c.raw = bytes.Clone(data)
	return nil
}

func (c ForgeConfig) MarshalJSON() ([]byte, error) { return bytes.Clone(c.raw), nil }
func (c *ForgeConfig) Base() *mirumconfig.Provider { return &c.placement }

func (c *ForgeConfig) Validate() error {
	if c.placement.Type == "" {
		return fmt.Errorf("%w: configuration type is required", provider.ErrInvalidConfig)
	}
	if c.placement.Type != "github" {
		return fmt.Errorf("%w: unknown configuration type %q", provider.ErrInvalidConfig, c.placement.Type)
	}
	return nil
}

func (c ForgeConfig) NewQueue(id, version string, pool *runtime.Pool, onError func(error)) (provider.Queue, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	var user *runtime.User
	if goruntime.GOOS != "windows" {
		var err error
		user, err = runtime.LookupUser("mirum")
		if err != nil {
			return nil, err
		}
	}
	return &provider.ProcessQueue{
		User: user,
		Pool: pool, OnError: onError,
		Command: []string{"mirum-github-queue"}, Config: bytes.Clone(c.raw),
		Instance: id, Version: version, Name: string(c.placement.ID),
	}, nil
}

type SlotConfig struct {
	mirumconfig.Sum[mirumconfig.Slot, struct {
		Pgroup *slotpgroup.Config `variant:"pgroup"`
	}]
}

func (c SlotConfig) executionConfig() ([]byte, error) {
	switch spec := c.Value().(type) {
	case *slotpgroup.Config:
		return json.Marshal(spec)
	default:
		return nil, errors.New("unsupported slot configuration")
	}
}

type SpaceConfig struct {
	mirumconfig.Sum[mirumconfig.Space, struct {
		Host *spacehost.Config `variant:"host"`
	}]
}

func (c SpaceConfig) NewSpace(pool SlotConfig, capacity int, providers map[string][]byte, processes *runtime.Pool) (space.Space, error) {
	switch spec := c.Value().(type) {
	case *spacehost.Config:
		user, err := lookupSpaceUser(spec.User)
		if err != nil {
			return nil, fmt.Errorf("space %q: %w", spec.ID, err)
		}
		command := runtime.Command{Path: "mirum-monitor", Dir: user.HomeDir, User: user, Env: user.Environ(), Stdout: os.Stdout, Stderr: os.Stderr}
		slotConfig, err := pool.executionConfig()
		if err != nil {
			return nil, err
		}
		config := &space.Config{
			Capacity:   uint64(capacity),
			Ephemeral:  pool.Base().Ephemeral,
			Slot:       pool.Base().Type,
			SlotConfig: slotConfig,
			Providers:  providers,
		}
		return spacehost.New(string(spec.ID), command, config, processes)
	default:
		return nil, space.ErrInvalidConfig
	}
}

func lookupSpaceUser(name string) (*runtime.User, error) {
	user, err := runtime.LookupUser(name)
	if err != nil {
		return nil, err
	}
	if err := user.ValidateSpace(); err != nil {
		return nil, err
	}
	return user, nil
}

// Built-in provider processes are an implementation detail, not user configuration.
func executionConfigs(dirs Directories) (map[string][]byte, error) {
	runtime, err := filepath.Abs(dirs.Runtime)
	if err != nil {
		return nil, err
	}
	settings, err := json.Marshal(struct{ Dir string }{runtime})
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(provider.ProcessConfig{
		Command: []string{"mirum-github-worker"}, Config: settings,
	})
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"github": data}, nil
}

var (
	help         = flag.Bool("help", false, "Show this help")
	version      = flag.Bool("version", false, "Show mirum-daemon version")
	config       = flag.String("config", "", "Path to the JSON or YAML config file")
	configCheck  = flag.Bool("config-check", false, "Validate daemon configuration and exit without starting processes")
	configFormat = flag.String("config-format", "", "Config syntax override: json or yaml (default: file extension)")
)

func main() {
	flag.Parse()
	if *help {
		flag.Usage()
		return
	}
	if *version {
		fmt.Println(mirumconfig.Version)
		return
	}

	if *config == "" {
		flag.Usage()
		os.Exit(1)
	}

	cfg, err := loadConfig(*config, *configFormat)
	if err != nil {
		slog.Error("Could not read config", "err", err)
		os.Exit(1)
	}

	if err := cfg.validateSpaceUsers(); err != nil {
		if *configCheck {
			// Only identity diagnostics are safe for automation to display.
			// Parsing/semantic errors may quote secret-bearing config values.
			data, _ := json.Marshal(struct {
				Kind    string `json:"kind"`
				Message string `json:"message"`
			}{Kind: "space_identity", Message: err.Error()})
			fmt.Println(string(data))
		}
		slog.Error("Invalid space identity", "err", err)
		os.Exit(1)
	}

	if *configCheck {
		return
	}

	if err := service.Run(context.Background(), "mirum", cfg.Directories.Logs, func(ctx context.Context) error {
		return runDaemon(ctx, cfg)
	}); err != nil {
		slog.Error("Daemon stopped", "err", err)
		os.Exit(1)
	}
}

func runDaemon(ctx context.Context, cfg *Config) (err error) {
	if goruntime.GOOS != "windows" && os.Geteuid() != 0 {
		return errors.New("mirum-daemon must run as root on Unix")
	}
	demands := make(Demands, len(cfg.Spaces))
	if err := demands.Init(cfg); err != nil {
		return fmt.Errorf("calculate space capacities: %w", err)
	}
	defer demands.Close()

	providers, err := executionConfigs(cfg.Directories)
	if err != nil {
		return err
	}
	controller, err := NewController(cfg, demands, providers)
	if err != nil {
		return fmt.Errorf("create controller: %w", err)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopDrain := notifyDrain(controller.Drain)
	defer stopDrain()

	return controller.Run(ctx)
}

func notifyDrain(drain func()) func() {
	drainSignal := runtime.UserSignal1()
	if drainSignal == nil {
		return func() {}
	}
	signals := make(chan os.Signal, 1)
	done, stopped := make(chan struct{}), make(chan struct{})
	signal.Notify(signals, drainSignal)
	go func() {
		defer close(stopped)
		for {
			select {
			case <-signals:
				drain()
			case <-done:
				return
			}
		}
	}()
	return func() {
		signal.Stop(signals)
		close(done)
		<-stopped
	}
}
