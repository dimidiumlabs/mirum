// SPDX-FileCopyrightText: 2026 Nikolay Govorov
// SPDX-License-Identifier: BSD-3-Clause

// Messages describe one monitor generation. Driver payloads remain opaque.
package space

import (
	"context"
	"errors"
	"fmt"

	"dimidiumlabs.io/mirum/internal/config"
	"dimidiumlabs.io/mirum/internal/driver"
	"dimidiumlabs.io/mirum/internal/slot"
)

const Version = config.Protocol

// Only stable public errors cross IPC; driver errors retain their message.
var wireErrors = map[string]error{
	"context.canceled": context.Canceled,
	"context.deadline": context.DeadlineExceeded,

	"slot.busy":              slot.ErrBusy,
	"slot.destroyed":         slot.ErrDestroyed,
	"slot.invalidRun":        slot.ErrInvalidRun,
	"slot.prepare":           slot.ErrPrepare,
	"slot.driverUnavailable": slot.ErrDriverUnavailable,
	"slot.unknown":           slot.ErrUnknown,
	"slot.unknownRun":        slot.ErrUnknownRun,

	"space.closed":        ErrClosed,
	"space.invalidConfig": ErrInvalidConfig,
	"space.unavailable":   ErrUnavailable,
	"space.unknown":       ErrUnknown,

	"driver.closed":            driver.ErrClosed,
	"driver.invalidConfig":     driver.ErrInvalidConfig,
	"driver.invalidJob":        driver.ErrInvalidJob,
	"driver.invalidStopReason": driver.ErrInvalidStopReason,
	"driver.leaseLost":         driver.ErrLeaseLost,
	"driver.unavailable":       driver.ErrUnavailable,
	"driver.unknown":           driver.ErrUnknown,
	"driver.unsupportedJob":    driver.ErrUnsupportedJob,
}

func EncodeError(err error) *WireError {
	if err == nil {
		return nil
	}
	m := &WireError{Message: err.Error()}
	for name, kind := range wireErrors {
		if errors.Is(err, kind) {
			m.Kind = name
			break
		}
	}
	return m
}

func (m *WireError) Err() error {
	if m == nil {
		return nil
	}
	if kind := wireErrors[m.Kind]; kind != nil {
		return fmt.Errorf("%s: %w", m.Message, kind)
	}
	return errors.New(m.Message)
}

func (m *Snapshot) State() State {
	return State{Capacity: m.Capacity, Slots: m.Slots, BusySlots: m.BusySlots, Running: m.Running, Queued: m.Queued}
}
