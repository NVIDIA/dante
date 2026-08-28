// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package tasklifecycle provides an in-process, best-effort notification hook
// for task state changes emitted by the workflow engine.
//
// Dante core does not need this package to execute tasks. It exists as a
// decoupling layer for cross-cutting report and metrics consumers: core can
// publish generic task states such as running, success, failed, and skipped
// without importing NemoClaw-specific metrics or any other task-family package.
// That matters for states tasks cannot self-report, such as skipped tasks,
// retry-policy aborts, and MinSuccesses failures.
//
// This package intentionally does not import stats, log, or any task package.
// Subscribers register filtered publishers so core workflow execution can emit
// generic lifecycle events without creating dependency cycles or forcing every
// Dante task into one metrics schema.
package tasklifecycle

import (
	"strings"
	"sync"
	"time"
)

// State is the normalized task lifecycle payload emitted by core. Fields are
// optional because not every transition has every value: skipped tasks have a
// reason but no attempt duration, while failed attempts usually have an error.
type State struct {
	State           string
	Status          string
	Attempt         int
	InvocationID    string
	InvocationIndex int
	Occurrence      int
	StartedAt       time.Time
	Duration        time.Duration
	Reason          string
	Error           string
	WorkflowName    string
}

// Event is a timestamped lifecycle transition retained for report consumers.
// History is process-local and reset at the beginning of each workflow.
type Event struct {
	TaskName   string
	RecordedAt time.Time
	State      State
}

// Filter lets a subscriber opt in to a subset of task names. Keep filters
// cheap and side-effect free; Publish evaluates them synchronously.
type Filter func(taskName string) bool

// Publisher receives lifecycle states after its filter accepts the task name.
// Publishers should be best-effort observers. They cannot return an error by
// design, so they cannot change workflow success/failure behavior.
type Publisher func(taskName string, state State)

type publisherRegistration struct {
	filter    Filter
	publisher Publisher
}

var (
	publishersMu sync.RWMutex
	publishers   []publisherRegistration
	historyMu    sync.RWMutex
	history      []Event
)

// BeginWorkflow clears lifecycle history before a new workflow begins.
func BeginWorkflow() {
	historyMu.Lock()
	defer historyMu.Unlock()
	history = nil
}

// Snapshot returns a copy of lifecycle events recorded for the current workflow.
func Snapshot() []Event {
	historyMu.RLock()
	defer historyMu.RUnlock()
	return append([]Event(nil), history...)
}

// Restore replaces process-local history with the exact successful prefix
// captured at a workflow boundary. Restored events are not republished to
// observers; their corresponding metric state is restored independently.
func Restore(events []Event) {
	historyMu.Lock()
	defer historyMu.Unlock()
	history = append([]Event(nil), events...)
}

// RegisterPublisher adds a process-local lifecycle observer. The filter should
// keep the observer narrowly scoped because every accepted event is delivered
// synchronously from the workflow engine's task execution path.
func RegisterPublisher(filter Filter, publisher Publisher) {
	if publisher == nil {
		return
	}
	publishersMu.Lock()
	defer publishersMu.Unlock()
	publishers = append(publishers, publisherRegistration{
		filter:    filter,
		publisher: publisher,
	})
}

// Publish sends a lifecycle state to all registered publishers whose filters
// accept taskName. Registrations are snapshotted before callbacks run so a
// publisher can register other publishers without deadlocking the workflow.
func Publish(taskName string, state State) {
	taskName = strings.TrimSpace(taskName)
	if taskName == "" {
		return
	}
	historyMu.Lock()
	history = append(history, Event{TaskName: taskName, RecordedAt: time.Now().UTC(), State: state})
	historyMu.Unlock()

	publishersMu.RLock()
	registrations := append([]publisherRegistration(nil), publishers...)
	publishersMu.RUnlock()

	for _, registration := range registrations {
		if registration.filter != nil && !registration.filter(taskName) {
			continue
		}
		safePublish(registration.publisher, taskName, state)
	}
}

func safePublish(publisher Publisher, taskName string, state State) {
	defer func() {
		// Lifecycle subscribers are optional observers for reports and metrics.
		// A panic in one subscriber must not change task success/failure
		// behavior or prevent later subscribers from receiving the event.
		_ = recover()
	}()
	publisher(taskName, state)
}

func resetForTest() {
	publishersMu.Lock()
	defer publishersMu.Unlock()
	publishers = nil
	historyMu.Lock()
	history = nil
	historyMu.Unlock()
}
