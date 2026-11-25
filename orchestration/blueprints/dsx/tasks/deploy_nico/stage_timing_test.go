// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages"
)

func timingMessages(t *testing.T) []string {
	t.Helper()
	var report map[string]log.TaskLog
	if err := json.Unmarshal([]byte(log.GetReport()), &report); err != nil {
		t.Fatal(err)
	}
	if len(report) != 1 {
		t.Fatalf("stage changed outer task attribution: %#v", report)
	}
	var messages []string
	for _, entries := range report["outer-task"].ActionLog {
		for _, entry := range entries {
			messages = append(messages, entry.Message)
		}
	}
	return messages
}

func timingFields(message string) map[string]string {
	fields := map[string]string{}
	for _, word := range strings.Fields(message) {
		if key, value, ok := strings.Cut(word, "="); ok {
			fields[key] = value
		}
	}
	return fields
}

func TestStageTimingPreservesValuesErrorsAndBoundaries(t *testing.T) {
	log.BeginWorkflow()
	log.SetTaskContext("outer-task", 2)
	t.Cleanup(log.BeginWorkflow)
	before := time.Now()
	var entered, leaving time.Time
	sentinel := errors.New("original stage error")
	wantResult := &struct{ Value int }{Value: 42}
	calls := 0
	for _, runError := range []error{nil, sentinel} {
		got, err := timedStageCall("test-stage", func() (*struct{ Value int }, error) {
			calls++
			entered = time.Now()
			time.Sleep(time.Millisecond)
			leaving = time.Now()
			return wantResult, runError
		})
		if got != wantResult || err != runError {
			t.Fatalf("stage result/error replaced: %p, %v", got, err)
		}
	}
	after := time.Now()
	if calls != 2 {
		t.Fatalf("callback ran %d times", calls)
	}
	messages := timingMessages(t)
	if len(messages) != 4 {
		t.Fatalf("expected two start/end pairs: %#v", messages)
	}
	starts := map[string]map[string]string{}
	ends := map[string]map[string]string{}
	statuses := map[string]bool{}
	for _, message := range messages {
		fields := timingFields(message)
		if strings.HasPrefix(message, "NICo stage started ") {
			starts[fields["stage_id"]] = fields
		} else if strings.HasPrefix(message, "NICo stage completed ") {
			ends[fields["stage_id"]] = fields
			statuses[fields["status"]] = true
		}
	}
	if len(starts) != 2 || len(ends) != 2 || !statuses["success"] || !statuses["error"] {
		t.Fatalf("missing unique stage pairs or statuses: %#v", messages)
	}
	for id, end := range ends {
		start, ok := starts[id]
		if !ok || start["started_at"] != end["started_at"] || end["stage"] != "test-stage" {
			t.Fatalf("unmatched timing boundaries: %#v", messages)
		}
		started, err := time.Parse(time.RFC3339Nano, start["started_at"])
		if err != nil {
			t.Fatal(err)
		}
		ended, err := time.Parse(time.RFC3339Nano, end["ended_at"])
		if err != nil {
			t.Fatal(err)
		}
		ns, err := strconv.ParseInt(end["duration_ns"], 10, 64)
		if err != nil || ns <= 0 || time.Duration(ns) > after.Sub(before) || started.Before(before) || ended.After(after) {
			t.Fatalf("timing outside actual invocation: %#v", end)
		}
		if end["status"] == "error" && (started.After(entered) || ended.Before(leaving) || time.Duration(ns) < leaving.Sub(entered)) {
			t.Fatalf("duration omitted callback execution: %#v", end)
		}
	}
}

func TestStageTimingPreservesPanic(t *testing.T) {
	log.BeginWorkflow()
	log.SetTaskContext("outer-task", 1)
	t.Cleanup(log.BeginWorkflow)
	sentinel := &struct{ Reason string }{"original panic"}
	func() {
		defer func() {
			if value := recover(); value != sentinel {
				t.Fatalf("panic replaced or suppressed: %#v", value)
			}
		}()
		_, _ = timedStageCall("panicking-stage", func() (int, error) { panic(sentinel) })
	}()
	messages := timingMessages(t)
	if len(messages) != 2 {
		t.Fatalf("missing panic timing pair: %#v", messages)
	}
	for _, message := range messages {
		if strings.HasPrefix(message, "NICo stage completed ") && timingFields(message)["status"] == "aborted" {
			return
		}
	}
	t.Fatalf("panic was not marked aborted: %#v", messages)
}

func TestStageTimingPreservesSkippedCallback(t *testing.T) {
	log.BeginWorkflow()
	log.SetTaskContext("outer-task", 1)
	t.Cleanup(log.BeginWorkflow)
	prior := &stages.Results{}
	calls := 0
	result, err := timedStage("skipped-stage", func(w tasks.WorkflowConfig, skip bool, gotPrior *stages.Results) (int, error) {
		calls++
		if !skip || gotPrior != prior || w.WorkflowName != "original-workflow" {
			t.Fatal("stage arguments changed")
		}
		log.Notice("skipped-stage skipped")
		return 7, nil
	}, tasks.WorkflowConfig{WorkflowName: "original-workflow"}, true, prior)
	if calls != 1 || result != 7 || err != nil {
		t.Fatalf("skip semantics changed: calls=%d result=%d error=%v", calls, result, err)
	}
	if len(timingMessages(t)) != 3 {
		t.Fatal("original skip log was lost")
	}
}
