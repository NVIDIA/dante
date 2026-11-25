// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
)

var stageSequence atomic.Uint64

// timedStage observes the existing call without interpreting its configuration
// or replacing the stage's result/error. In particular, skipped stages still
// execute their own skip handling and keep their existing result semantics.
func timedStage[C, R any](name string, run func(tasks.WorkflowConfig, C, *stages.Results) (R, error), w tasks.WorkflowConfig, conf C, prior *stages.Results) (R, error) {
	return timedStageCall(name, func() (R, error) { return run(w, conf, prior) })
}

// Timings remain action records under the current outer task. They are nested
// intervals, not additional task lifecycle events to sum into workflow totals.
// A timestamp plus process-local sequence distinguishes repeated stages and
// retries, including logs restored from an earlier workflow process.
func timedStageCall[R any](name string, run func() (R, error)) (result R, err error) {
	started := time.Now()
	id := fmt.Sprintf("%d-%d", started.UnixNano(), stageSequence.Add(1))
	log.Notice("NICo stage started", "stage", name, "stage_id", id,
		"started_at", started.UTC().Format(time.RFC3339Nano))
	returned := false
	defer func() {
		ended := time.Now()
		status := "success"
		if !returned {
			status = "aborted"
		} else if err != nil {
			status = "error"
		}
		log.Notice("NICo stage completed", "stage", name, "stage_id", id,
			"started_at", started.UTC().Format(time.RFC3339Nano),
			"ended_at", ended.UTC().Format(time.RFC3339Nano),
			"duration_ns", ended.Sub(started).Nanoseconds(), "status", status)
	}()
	result, err = run()
	returned = true
	return result, err
}
