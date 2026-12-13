// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"time"

	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/driver"
)

func ServeQueue(ctx context.Context, conn net.Conn) error {
	client := &driver.QueueClient{New: func(start *driver.QueueStart) (driver.Queue, error) {
		var config ForgeConfig
		if err := json.Unmarshal(start.Config, &config, json.RejectUnknownMembers(true)); err != nil {
			return nil, errors.Join(driver.ErrInvalidConfig, err)
		}
		config.ID = mirumconfig.ID(start.Name)
		queue, err := config.NewQueue(start.Instance, start.Version)
		if err != nil {
			return nil, errors.Join(driver.ErrInvalidConfig, err)
		}
		return retryQueue{queue}, nil
	}}
	return client.Connect(ctx, conn)
}

// Retry acquisition without replacing the process that owns delivered handles.
type retryQueue struct{ driver.Queue }

func (q retryQueue) Serve(ctx context.Context, demand driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		delay := mirumconfig.QueueRetryMin
		for ctx.Err() == nil {
			for handle := range q.Queue.Serve(ctx, demand) {
				select {
				case jobs <- handle:
					delay = mirumconfig.QueueRetryMin
				case <-ctx.Done():
					cleanup, cancel := context.WithTimeout(context.Background(), mirumconfig.JobCleanupTimeout)
					handle.Finish(cleanup, driver.Canceled, nil)
					handle.Close(cleanup)
					cancel()
				}
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			delay = min(delay*2, mirumconfig.QueueRetryMax)
		}
	}()
	return jobs
}
