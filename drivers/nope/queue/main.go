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

type queue struct{}

func (queue) Serve(ctx context.Context, _ driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	context.AfterFunc(ctx, func() { close(jobs) })
	return jobs
}

func main() {
	conn, err := runtime.InheritedConnection(os.Args[1:])
	if err != nil {
		log.Fatal(err)
	}
	client := driver.QueueClient{New: func(*driver.QueueStart) (driver.Queue, error) {
		return queue{}, nil
	}}
	if err := client.Connect(context.Background(), conn); err != nil {
		log.Fatal(err)
	}
}
