// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"log"
	"os"

	"dimidiumlabs.io/mirum/internal/driver"
	"dimidiumlabs.io/mirum/internal/runtime"
)

type run struct{ done chan error }

func (r run) Done() <-chan error                          { return r.done }
func (run) Result() (driver.Result, []byte)               { return driver.Succeeded, nil }
func (run) Stop(context.Context, driver.StopReason) error { return nil }

func main() {
	conn, err := runtime.InheritedConnection(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	client := driver.WorkerClient{Start: func(context.Context, *driver.TaskStart) (driver.Run, error) {
		done := make(chan error, 1)
		done <- nil
		close(done)
		return run{done}, nil
	}}
	if err := client.Connect(context.Background(), conn); err != nil {
		log.Fatal(err)
	}
}
