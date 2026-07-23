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
