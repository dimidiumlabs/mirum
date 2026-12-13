// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"dimidiumlabs.io/mirum/engine/internal/resource"
	mirumconfig "dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/driver"
	"dimidiumlabs.io/mirum/internal/space"
)

func (v *Controller) Failed() <-chan struct{} { return v.failed }

// Submit starts execution. The acquired job remains in its owner's resource heap through
// finalization, including on dispatch failure.
func (v *Controller) Submit(job *acquiredJob) {
	if err := v.initializeOwnership(); err != nil {
		v.recordFailure(err)
		job.finalization.result = driver.Abandoned
		job.executionFinished()
		return
	}
	ctx := job.ctx
	v.mu.Lock()
	if v.closed {
		v.mu.Unlock()
		v.recordFailure(space.ErrClosed)
		job.finalization.result = driver.Abandoned
		job.executionFinished()
		return
	}
	v.runTasks.Add(1)
	v.mu.Unlock()
	go func() {
		defer v.runTasks.Done()
		defer job.executionFinished()
		host := v.spaces[job.space]
		var err error
		result := driver.Failed
		if host == nil {
			err = fmt.Errorf("unknown space %q", job.space)
			job.finalization.result = result
		} else {
			result, err = runJob(ctx, job.handle, host.environment, controllerOptions{Name: job.forge, finalization: &job.finalization}, mirumconfig.JobCancelGrace)
		}
		slog.Info("Job completed", "forge", job.forge, "job", job.handle.Job().ID(), "result", result.String(), "err", err)
		// Execution errors belong to this job. Finalization is a separate resource collection
		// operation and may retain ownership or expand the damaged scope.
		if host == nil {
			v.recordFailure(fmt.Errorf("forge %q, space %q: %w", job.forge, job.space, err))
		}
	}()
}

func (v *Controller) recordFailure(err error) {
	v.mu.Lock()
	v.failure = errors.Join(v.failure, err)
	v.mu.Unlock()
	v.failOnce.Do(func() { close(v.failed) })
}

// controllerOptions identifies the forge for execution diagnostics.
type controllerOptions struct {
	Name         string
	finalization *jobFinalization
}

// runJob keeps supervision alive through execution cleanup and completion.
func runJob(ctx context.Context, job driver.Handle, environment space.Space, options controllerOptions, grace time.Duration) (result driver.Result, err error) {
	result = driver.Failed
	var data []byte
	var local driver.Run
	defer func() {
		finalization := options.finalization
		if finalization == nil {
			finalization = &jobFinalization{}
		}
		finalization.handle, finalization.local = job, local
		finalization.result, finalization.data = result, data
		if options.finalization == nil {
			// Standalone callers retain the synchronous lifecycle contract.
			cleanupErr := finalization.Shutdown(context.WithoutCancel(ctx), resource.Term)
			err = errors.Join(err, cleanupErr, finalization.loss)
		}
	}()
	if grace < 0 {
		return result, errors.New("negative job cancellation timeout")
	}
	if grace == 0 {
		grace = mirumconfig.JobCancelGrace
	}
	if stopped, status, cause := pendingStop(ctx, job); stopped {
		return status, cause
	}
	description := job.Job()
	startCtx, stopStart := context.WithCancel(ctx)
	defer stopStart()
	type startedRun struct {
		run driver.Run
		err error
	}
	started := make(chan startedRun, 1)
	events := job.Events()
	go func() {
		r, err := environment.Run(startCtx, description)
		started <- startedRun{r, err}
	}()
	select {
	case startedRun := <-started:
		local, err = startedRun.run, startedRun.err
		if err != nil {
			if errors.Is(err, context.Canceled) && errors.Is(context.Cause(ctx), errJobShutdown) {
				return driver.Canceled, nil
			}
			return result, err
		}
	case event, ok := <-events:
		stopStart()
		local = (<-started).run
		if local == nil {
			return stoppedJob(event, ok)
		}
		pending := make(chan driver.Event, 1)
		if ok {
			pending <- event
		} else {
			close(pending)
		}
		events = pending
	case <-ctx.Done():
		stopStart()
		local = (<-started).run
		if local == nil {
			if errors.Is(context.Cause(ctx), errJobShutdown) {
				return driver.Canceled, nil
			}
			return driver.Canceled, ctx.Err()
		}
	}
	result, data, err = executeJob(ctx, events, local, grace)
	return result, err
}

func pendingStop(ctx context.Context, job driver.Handle) (bool, driver.Result, error) {
	if err := ctx.Err(); err != nil {
		if errors.Is(context.Cause(ctx), errJobShutdown) {
			return true, driver.Canceled, nil
		}
		return true, driver.Canceled, err
	}
	select {
	case event, ok := <-job.Events():
		status, cause := stoppedJob(event, ok)
		return true, status, cause
	default:
		return false, driver.Unknown, nil
	}
}

func eventError(event driver.Event) error {
	if event.Err != nil {
		return event.Err
	}
	return fmt.Errorf("job supervision failed (event %d)", event.Type)
}

func executeJob(ctx context.Context, events <-chan driver.Event, local driver.Run, grace time.Duration) (driver.Result, []byte, error) {
	var cause error
	result, shutdownRequested := driver.Canceled, false
	for cause == nil {
		select {
		case err := <-local.Done():
			return jobOutcome(local, err)
		case <-ctx.Done():
			cause, shutdownRequested = ctx.Err(), true
			if errors.Is(context.Cause(ctx), errJobShutdown) {
				cause = errJobCanceled
			}
		case event, ok := <-events:
			if !ok {
				cause = errors.New("job supervision stopped while execution was running")
				break
			}
			switch event.Type {
			case driver.Cancellation:
				if event.Grace > 0 {
					grace = event.Grace
				}
				cause = errJobCanceled
			case driver.Shutdown:
				cause, shutdownRequested = errJobCanceled, true
			case driver.LeaseLost:
				cause, result = eventError(event), driver.Abandoned
			case driver.NetworkError:
				cause = eventError(event)
			default:
				cause = errors.New("unsupported job supervision event")
			}
		}
	}
	shutdown, cancelShutdown := context.WithTimeout(context.WithoutCancel(ctx), grace)
	defer cancelShutdown()
	send, cancel := context.WithTimeout(shutdown, mirumconfig.ControlTimeout)
	var sendErr error
	if shutdownRequested {
		sendErr = local.Stop(send, driver.StopShutdown)
	} else {
		sendErr = local.Stop(send, driver.StopCancel)
	}
	cancel()
	// A failed send may mean that the process has already completed.
	select {
	case exitErr := <-local.Done():
		actual, data, exitErr := jobOutcome(local, exitErr)
		if errors.Is(cause, errJobCanceled) {
			cause = nil
		}
		return actual, data, errors.Join(cause, exitErr)
	case <-shutdown.Done():
	}
	force, cancelForce := context.WithTimeout(context.WithoutCancel(ctx), mirumconfig.ControlTimeout)
	defer cancelForce()
	stopErr := local.Stop(force, driver.StopForce)
	if errors.Is(cause, errJobCanceled) {
		cause = errors.New("run exceeded cancellation timeout")
	}
	exitErr := <-local.Done()
	_, data := local.Result()
	return result, data, errors.Join(cause, sendErr, stopErr, exitErr)
}

var errJobCanceled = errors.New("job canceled by server")

func jobOutcome(local driver.Run, err error) (driver.Result, []byte, error) {
	result, data := local.Result()
	if !result.Valid() {
		result = driver.Failed
	}
	return result, data, err
}

func stoppedJob(event driver.Event, ok bool) (driver.Result, error) {
	if !ok {
		return driver.Failed, errors.New("job supervision stopped before execution")
	}
	switch event.Type {
	case driver.Cancellation, driver.Shutdown:
		return driver.Canceled, nil
	case driver.LeaseLost:
		return driver.Abandoned, eventError(event)
	default:
		return driver.Failed, eventError(event)
	}
}
