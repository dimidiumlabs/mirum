// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/runtime"
)

var (
	help      = flag.Bool("help", false, "Show this help")
	version   = flag.Bool("version", false, "Show mirum-monitor version")
	directory = flag.String("dir", "", "Space directory to create and enter after initialization")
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

	if flag.NArg() != 2 {
		flag.Usage()
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if err := serve(ctx, flag.Args()); err != nil {
		slog.Error("Monitor stopped", "err", err)
		os.Exit(1)
	}
}

func serve(ctx context.Context, args []string) (err error) {
	conn, err := runtime.InternalConnection(ctx, args)
	if err != nil {
		return fmt.Errorf("Coudn't connect to admin sock: %w", err)
	}

	r := newRPC(conn)
	defer r.Close()

	if err := r.Handshake(ctx); err != nil {
		if errors.Is(err, net.ErrClosed) {
			return nil
		}
		return err
	}

	if *directory != "" {
		if err := os.MkdirAll(*directory, 0700); err != nil {
			return fmt.Errorf("create space directory: %w", err)
		}
		if err := os.Chdir(*directory); err != nil {
			return fmt.Errorf("enter space directory: %w", err)
		}
	}

	s, err := NewMonitor(r)
	if err != nil {
		return err
	}
	defer func() {
		r.Close()
		err = errors.Join(err, s.close())
	}()
	return s.Serve(ctx)
}
