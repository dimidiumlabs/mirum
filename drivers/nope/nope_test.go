// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

package nope_test

import (
	"context"
	"flag"
	"testing"
	"time"

	d "dimidiumlabs.io/mirum/internal/driver"
	"dimidiumlabs.io/mirum/internal/runtime"
	"github.com/bazelbuild/rules_go/go/runfiles"
	"google.golang.org/grpc"
)

var binaries = map[string]*string{"queue": flag.String("queue", "", "queue executable"), "worker": flag.String("worker", "", "worker executable")}

type peer struct {
	d.UnimplementedQueueServiceServer
	d.UnimplementedWorkerServiceServer
	t    *testing.T
	done chan error
}

func (p *peer) Session(s grpc.BidiStreamingServer[d.QueueOutput, d.QueueInput]) error {
	ready, err := s.Recv()
	if err != nil || !ready.GetReady() {
		p.t.Errorf("ready: %v, %v", ready, err)
		return err
	}
	if err = s.Send(&d.QueueInput{Command: &d.QueueInput_Start{Start: &d.QueueStart{Config: make([]byte, 120000)}}}); err != nil {
		return err
	}
	init, err := s.Recv()
	if err != nil || init.GetInitialized() == nil || init.GetInitialized().Error != nil {
		p.t.Errorf("init: %v, %v", init, err)
		return err
	}
	if err = s.Send(&d.QueueInput{Command: &d.QueueInput_StopAcquisition{StopAcquisition: true}}); err != nil {
		return err
	}
	stopped, err := s.Recv()
	if !stopped.GetAcquisitionStopped() {
		p.t.Errorf("stop: %v, %v", stopped, err)
	}
	p.done <- err
	return nil
}

func (p *peer) Execute(s grpc.BidiStreamingServer[d.TaskEvent, d.TaskCommand]) error {
	ready, err := s.Recv()
	if err != nil || !ready.GetReady() {
		p.t.Errorf("ready: %v, %v", ready, err)
		return err
	}
	if err = s.Send(&d.TaskCommand{Command: &d.TaskCommand_Control{Control: &d.WorkerRequest{Id: 300, Method: &d.WorkerRequest_Status{Status: true}}}}); err != nil {
		return err
	}
	status, err := s.Recv()
	if err != nil || status.GetReply().GetId() != 300 {
		p.t.Errorf("status: %v, %v", status, err)
		return err
	}
	if err = s.Send(&d.TaskCommand{Command: &d.TaskCommand_Start{Start: &d.TaskStart{}}}); err != nil {
		return err
	}
	result, err := s.Recv()
	if result.GetOutcome().GetResult() != uint32(d.Succeeded) {
		p.t.Errorf("result: %v, %v", result, err)
	}
	p.done <- err
	return nil
}

func TestDriver(t *testing.T) {
	for _, part := range []string{"queue", "worker"} {
		t.Run(part, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			server := grpc.NewServer()
			defer server.Stop()
			p := &peer{t: t, done: make(chan error, 1)}
			d.RegisterQueueServiceServer(server, p)
			d.RegisterWorkerServiceServer(server, p)

			path, err := runfiles.Rlocation(*binaries[part])
			if err != nil {
				t.Fatal(err)
			}
			child, err := (&runtime.Pool{}).Start(ctx, runtime.ChildSpec{Command: runtime.Command{Path: path}})
			if err != nil {
				t.Fatal(err)
			}
			defer child.Close(0)
			go server.Serve(child.Connection().Listener())
			select {
			case <-child.Done():
				if err := child.Err(); err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case err := <-p.done:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}
