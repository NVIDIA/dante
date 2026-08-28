// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasklifecycle

import (
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestPublishUsesRegisteredFilters(t *testing.T) {
	resetForTest()
	defer resetForTest()

	var received []string
	RegisterPublisher(func(taskName string) bool {
		return taskName == "target-task"
	}, func(taskName string, state State) {
		received = append(received, taskName+":"+state.State)
	})

	Publish("target-task", State{
		State:     "running",
		Attempt:   1,
		StartedAt: time.UnixMilli(123),
	})
	Publish("other-task", State{State: "running"})

	assert.DeepEqual(t, received, []string{"target-task:running"})
}

func TestPublishRecoversPublisherPanic(t *testing.T) {
	resetForTest()
	defer resetForTest()

	received := false
	RegisterPublisher(nil, func(taskName string, state State) {
		panic("subscriber failed")
	})
	RegisterPublisher(nil, func(taskName string, state State) {
		received = true
	})

	Publish("target-task", State{State: "running"})

	assert.Assert(t, received)
}

func TestSnapshotRetainsInvocationEventsAndBeginWorkflowClearsThem(t *testing.T) {
	resetForTest()
	defer resetForTest()

	Publish("validate-nico", State{State: "running", InvocationID: "workflow:2:1:validate-nico", InvocationIndex: 2, Occurrence: 1})
	events := Snapshot()
	assert.Equal(t, len(events), 1)
	assert.Equal(t, events[0].TaskName, "validate-nico")
	assert.Equal(t, events[0].State.InvocationIndex, 2)
	assert.Assert(t, !events[0].RecordedAt.IsZero())

	BeginWorkflow()
	assert.Equal(t, len(Snapshot()), 0)
}

func TestRestoreReplacesHistoryWithoutRepublishing(t *testing.T) {
	resetForTest()
	defer resetForTest()

	published := 0
	RegisterPublisher(nil, func(taskName string, state State) {
		published++
	})
	Publish("failed-task", State{State: "failed"})
	restored := []Event{{
		TaskName:   "successful-task",
		RecordedAt: time.Unix(100, 0),
		State:      State{State: "success", InvocationIndex: 1},
	}}
	Restore(restored)

	assert.Equal(t, published, 1)
	assert.DeepEqual(t, Snapshot(), restored)
}
