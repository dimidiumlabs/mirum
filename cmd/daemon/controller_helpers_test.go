// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"dimidiumlabs.io/mirum/internal/driver"
	"dimidiumlabs.io/mirum/internal/space"
)

type fakeSpace struct {
	job     *fakeJob
	created int
	prepare func(context.Context) error
	calls   *[]string
}

func (*fakeSpace) Destroy() error { return nil }

func (*fakeSpace) Name() string { return "test-space" }

func (*fakeSpace) Status() space.Status { return space.Ready }

func (*fakeSpace) State(context.Context) (space.State, error) {
	return space.State{}, nil
}

func (*fakeSpace) Type() string { return "test" }

func (*fakeSpace) Cwd() string { return "" }

func (f *fakeSpace) Run(ctx context.Context, _ driver.Job) (driver.Run, error) {
	f.created++
	if f.prepare != nil {
		if err := f.prepare(ctx); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.job.started = true
	if f.job.onRun != nil {
		f.job.onRun()
	}
	return f.job.local, nil
}

type fakeQueue struct{ job *fakeJob }

func (q *fakeQueue) Serve(ctx context.Context, capacity driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		reservation := capacity.Reserve()
		if err := reservation.Wait(ctx); err != nil {
			reservation.Close()
			return
		}
		q.job.reservation = reservation
		select {
		case jobs <- q.job:
		case <-ctx.Done():
			q.job.Close(context.Background())
		}
	}()
	return jobs
}

type fakeJob struct {
	events      chan driver.Event
	local       *fakeRun
	onRun       func()
	calls       *[]string
	result      driver.Result
	finishErr   error
	closeErr    error
	reservation driver.Reservation
	closeOnce   sync.Once
	started     bool
}

func (*fakeJob) ID() string { return "test-job" }

func (j *fakeJob) Events() <-chan driver.Event { return j.events }

func (j *fakeJob) Job() driver.Job { return &fakeDescription{} }

type fakeDescription struct{}

func (*fakeDescription) Type() string { return "test" }

func (*fakeDescription) ID() string { return "test-job" }

func (*fakeDescription) Marshal() ([]byte, error) { panic("controller must not serialize Job") }

func (*fakeDescription) Unmarshal([]byte) error { return nil }

func (j *fakeJob) Finish(_ context.Context, result driver.Result, _ []byte) error {
	j.result = result
	*j.calls = append(*j.calls, "finish")
	return j.finishErr
}

func (j *fakeJob) Close(context.Context) error {
	j.closeOnce.Do(func() {
		*j.calls = append(*j.calls, "job-close")
		if j.reservation != nil {
			j.reservation.Close()
		}
	})
	return j.closeErr
}

type fakeRun struct {
	done     chan error
	ready    chan struct{}
	result   driver.Result
	calls    *[]string
	stop     func()
	finished sync.Once
	closed   sync.Once
}

func (r *fakeRun) finish(result driver.Result) {
	r.finished.Do(func() { r.result = result; close(r.ready); r.done <- nil; close(r.done) })
}

func (r *fakeRun) Done() <-chan error { return r.done }

func (r *fakeRun) Result() (driver.Result, []byte) {
	select {
	case <-r.ready:
		return r.result, nil
	default:
		return driver.Unknown, nil
	}
}

func (r *fakeRun) Stop(_ context.Context, reason driver.StopReason) error {
	switch reason {
	case driver.StopCancel, driver.StopShutdown:
		command := "cancel"
		if reason == driver.StopShutdown {
			command = "shutdown"
		}
		*r.calls = append(*r.calls, command)
		if r.stop != nil {
			r.stop()
		}
	case driver.StopForce:
		r.closed.Do(func() {
			*r.calls = append(*r.calls, "run-close")
			r.finish(driver.Unknown)
		})
	default:
		return driver.ErrInvalidStopReason
	}
	return nil
}

func fakeController(t *testing.T) (*demand, *fakeSpace, *fakeJob, *[]string) {
	t.Helper()
	calls := &[]string{}
	environment := &fakeSpace{calls: calls}
	host := newDemand(1)
	t.Cleanup(func() { host.Close() })
	run := &fakeRun{done: make(chan error, 1), ready: make(chan struct{}), calls: calls}
	run.stop = func() { run.finish(driver.Canceled) }
	job := &fakeJob{events: make(chan driver.Event, 1), local: run, calls: calls}
	environment.job = job
	return host, environment, job, calls
}

type queueSession struct {
	ctx  context.Context
	jobs chan driver.Handle
}

type reopeningQueue struct{ sessions chan queueSession }

func (q *reopeningQueue) Serve(ctx context.Context, _ driver.Demand) <-chan driver.Handle {
	input := make(chan driver.Handle)
	output := make(chan driver.Handle)
	q.sessions <- queueSession{ctx: ctx, jobs: input}
	go func() {
		defer close(output)
		for {
			select {
			case handle, ok := <-input:
				if !ok {
					return
				}
				select {
				case output <- handle:
				case <-ctx.Done():
					finishUnstarted(ctx, handle, driver.Canceled)
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return output
}

type handoffQueue struct {
	handle   driver.Handle
	received chan struct{}
}

func (q *handoffQueue) Serve(ctx context.Context, d driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		jobs <- q.handle
		close(q.received)
		<-ctx.Done()
	}()
	return jobs
}

// A queue must finish before its shared space is destroyed.
type waitingQueue struct {
	ready   chan struct{}
	stopped chan struct{}
}

func (q *waitingQueue) Serve(ctx context.Context, _ driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	close(q.ready)
	go func() {
		<-ctx.Done()
		close(q.stopped)
		close(jobs)
	}()
	return jobs
}

// openQueue delivers one job and keeps its stream open until acquisition stops.
// Unlike fakeQueue's finite stream, this does not trigger queue reopening.
type openQueue struct{ job *fakeJob }

func (q *openQueue) Serve(ctx context.Context, demand driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		for handle := range (&fakeQueue{q.job}).Serve(ctx, demand) {
			select {
			case jobs <- handle:
			case <-ctx.Done():
				finishUnstarted(ctx, handle, driver.Canceled)
			}
		}
		<-ctx.Done()
	}()
	return jobs
}

type closingSpace struct {
	space.Space
	destroy func() error
}

func (s *closingSpace) Destroy() error { return s.destroy() }

type invalidConfigQueue struct {
	ready <-chan struct{}
	fail  func(error)
}

func (q *invalidConfigQueue) Serve(ctx context.Context, _ driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		select {
		case <-q.ready:
			q.fail(fmt.Errorf("forge broken: %w", driver.ErrInvalidConfig))
		case <-ctx.Done():
		}
	}()
	return jobs
}

type finalizationHandle struct {
	*fakeJob
	key                           string
	gate                          <-chan struct{}
	finishFailures, closeFailures int
	finishCalls, closeCalls       int
}

func (h *finalizationHandle) Job() driver.Job {
	return &driver.OpaqueJob{Key: h.key, Driver: "test"}
}

func (h *finalizationHandle) Finish(ctx context.Context, result driver.Result, data []byte) error {
	h.finishCalls++
	if h.finishFailures > 0 {
		h.finishFailures--
		return driver.ErrUnavailable
	}
	return h.fakeJob.Finish(ctx, result, data)
}

func (h *finalizationHandle) Close(ctx context.Context) error {
	h.closeCalls++
	if h.closeFailures > 0 {
		h.closeFailures--
		return driver.ErrUnavailable
	}
	return h.fakeJob.Close(ctx)
}

type gatedQueue struct{ handles []*finalizationHandle }

func (q *gatedQueue) Serve(ctx context.Context, demand driver.Demand) <-chan driver.Handle {
	jobs := make(chan driver.Handle)
	go func() {
		defer close(jobs)
		for _, handle := range q.handles {
			if handle.gate != nil {
				select {
				case <-handle.gate:
				case <-ctx.Done():
					return
				}
			}
			reservation := demand.Reserve()
			if err := reservation.Wait(ctx); err != nil {
				reservation.Close()
				return
			}
			handle.reservation = reservation
			select {
			case jobs <- handle:
			case <-ctx.Done():
				handle.Close(context.Background())
				return
			}
		}
		<-ctx.Done()
	}()
	return jobs
}

type runSpace struct {
	space.Space
	run func(context.Context, driver.Job) (driver.Run, error)
}

func (s *runSpace) Run(ctx context.Context, job driver.Job) (driver.Run, error) {
	return s.run(ctx, job)
}

type cleanupRun struct {
	driver.Run
	forceFailures int
	wedged        bool
}

func (r *cleanupRun) Stop(ctx context.Context, reason driver.StopReason) error {
	if reason == driver.StopForce {
		if r.forceFailures > 0 {
			r.forceFailures--
			return space.ErrUnavailable
		}
		if r.wedged {
			return nil
		}
	}
	return r.Run.Stop(ctx, reason)
}
