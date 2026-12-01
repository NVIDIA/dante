// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/tasks"
)

// ActionLog represents a single log entry
type ActionLog struct {
	Level     string `json:"level"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp"`
}

type TaskLog struct {
	TargetHost string    `json:"target_host,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	// function -> logs
	ActionLog map[string][]ActionLog `json:"action_log"`
	Links     []Link                 `json:"links"`
}

var (
	actionMu       sync.RWMutex
	currentAttempt int
	taskMap        = make(map[string]TaskLog)

	currentTask      string
	timeOfLastAction time.Time

	// Stream capture accounting is separate from normal action logging because
	// only stdout/stderr streams can grow unbounded. The key includes the task
	// attempt so retries get their own capture budget and a noisy failed attempt
	// does not hide useful output from the next attempt.
	streamCaptureBytes     = make(map[string]int)
	streamCaptureTruncated = make(map[string]bool)
	// Error-reason logging is attempt-scoped because command wrappers and the
	// workflow engine can both observe the same failure. Keeping a tiny shared
	// marker here prevents duplicate "Error Reason" lines while preserving a
	// fresh reason for later retries of the same task.
	errorReasonLogged = make(map[string]bool)
)

// SetWorkflowTarget records the configured SSH endpoint with the report that owns it.
func SetWorkflowTarget(host string) {
	if host == "" {
		return
	}
	actionMu.Lock()
	defer actionMu.Unlock()
	entry := taskMap[globalLinksTask]
	entry.TargetHost = host
	taskMap[globalLinksTask] = entry
}

// BeginWorkflow clears process-local action history before a workflow starts.
// Resume restores the selected checkpoint prefix immediately after this reset.
func BeginWorkflow() {
	actionMu.Lock()
	defer actionMu.Unlock()
	currentAttempt = 0
	currentTask = ""
	timeOfLastAction = time.Time{}
	taskMap = make(map[string]TaskLog)
	streamCaptureBytes = make(map[string]int)
	streamCaptureTruncated = make(map[string]bool)
	errorReasonLogged = make(map[string]bool)
}

func setActionTask(task string, attempt int) {
	if task == " " {
		return
	}
	actionMu.Lock()
	defer actionMu.Unlock()

	currentTask = task
	// TODO
	// Segment logs by the attempt number
	// For now, append all logs to an ever-growing ActionLog
	currentAttempt = attempt
	if task == "" {
		return
	}

	if _, exists := taskMap[task]; !exists {
		taskMap[task] = TaskLog{
			ActionLog: make(map[string][]ActionLog),
			StartedAt: time.Now(),
		}
	}
}

func registerActionTask(task string) {
	if task == "" || task == " " {
		return
	}
	actionMu.Lock()
	defer actionMu.Unlock()

	if _, exists := taskMap[task]; !exists {
		// Some task states are produced by the workflow engine before the task
		// emits its own log line, especially skipped tasks. Create the bucket
		// lazily here so report.json can still represent those tasks without
		// requiring fake log records.
		taskMap[task] = TaskLog{
			ActionLog: make(map[string][]ActionLog),
			StartedAt: time.Now(),
		}
	}
}

func recordAction(funcName, level, msg string) {
	actionMu.Lock()
	defer actionMu.Unlock()

	if currentTask == "" {
		return
	}

	appendActionLogLocked(currentTask, funcName, level, msg)
}

// recordStreamAction stores the report/log.json copy of streamed stdout/stderr
// with a per-task-attempt cap. It must not be used for normal Dante log calls:
// those messages are control-plane diagnostics and should remain uncapped.
func recordStreamAction(funcName, level, msg string) {
	actionMu.Lock()
	defer actionMu.Unlock()

	if currentTask == "" {
		return
	}

	limit := streamCaptureMaxBytes
	if limit <= 0 {
		limit = defaultStreamCaptureMaxBytes
	}

	key := streamCaptureKey(currentTask, currentAttempt)
	captured := streamCaptureBytes[key]
	if captured >= limit {
		appendStreamCaptureLimitLocked(key, currentTask, funcName, level, limit)
		return
	}

	remaining := limit - captured
	if len(msg) > remaining {
		// The cap is a storage budget, so it is measured in bytes. Repair UTF-8
		// after slicing so a multibyte character cut at the boundary cannot
		// corrupt log.json.
		msg = strings.ToValidUTF8(msg[:remaining], "")
		streamCaptureBytes[key] = limit
		if msg != "" {
			appendActionLogLocked(currentTask, funcName, level, msg)
		}
		appendStreamCaptureLimitLocked(key, currentTask, funcName, level, limit)
		return
	}

	streamCaptureBytes[key] = captured + len(msg)
	appendActionLogLocked(currentTask, funcName, level, msg)
}

func appendStreamCaptureLimitLocked(key, task, funcName, level string, limit int) {
	// Emit one explicit truncation marker per task attempt. Repeating this for
	// every skipped stream line would defeat the purpose of the capture cap.
	if streamCaptureTruncated[key] {
		return
	}
	streamCaptureTruncated[key] = true
	appendActionLogLocked(task, funcName, level, fmt.Sprintf("%s max_bytes=%d", streamCaptureTruncatedMessage, limit))
}

func appendActionLogLocked(taskName, funcName, level, msg string) {
	msg = secrets.Text(msg)
	task := taskMap[taskName]
	if task.ActionLog == nil {
		// Most callers create the bucket through SetTaskContext/RegisterTask.
		// Keep this fallback so late or test-only action writes do not panic.
		task.ActionLog = make(map[string][]ActionLog)
		task.StartedAt = time.Now()
	}
	if _, exists := task.ActionLog[funcName]; !exists {
		task.ActionLog[funcName] = make([]ActionLog, 0)
	}

	ts := time.Now()
	timeOfLastAction = ts

	task.ActionLog[funcName] = append(
		task.ActionLog[funcName],
		ActionLog{
			Level:     level,
			Message:   msg,
			Timestamp: ts.Format(tasks.PreciseTimeFormat),
		},
	)
	taskMap[taskName] = task
}

func streamCaptureKey(task string, attempt int) string {
	// The current action log still stores attempts together, but stream capture
	// budgets are attempt-scoped to avoid one noisy retry starving later output.
	return fmt.Sprintf("%s#%d", task, attempt)
}

func getActionLogs() string {
	actionMu.RLock()
	defer actionMu.RUnlock()

	jsonBytes, err := json.MarshalIndent(secrets.Copy(taskMap), "", "  ")
	if err != nil {
		return fmt.Sprintf("Error generating action logs: %v", err)
	}

	return string(jsonBytes)
}

// MergeReport restores task logs from an earlier process before a resumed
// workflow appends new lifecycle and task output. Existing in-process entries
// are retained after the persisted entries so status inference observes the
// resumed transitions last.
func MergeReport(content []byte) error {
	persisted := map[string]TaskLog{}
	if err := json.Unmarshal(content, &persisted); err != nil {
		return fmt.Errorf("failed to parse persisted action log: %w", err)
	}

	actionMu.Lock()
	defer actionMu.Unlock()
	for taskName, restored := range persisted {
		current, exists := taskMap[taskName]
		if !exists {
			taskMap[taskName] = restored
			continue
		}
		if current.StartedAt.IsZero() || (!restored.StartedAt.IsZero() && restored.StartedAt.Before(current.StartedAt)) {
			current.StartedAt = restored.StartedAt
		}
		mergedActions := make(map[string][]ActionLog, len(restored.ActionLog)+len(current.ActionLog))
		for activity, entries := range restored.ActionLog {
			mergedActions[activity] = append([]ActionLog(nil), entries...)
		}
		for activity, entries := range current.ActionLog {
			mergedActions[activity] = append(mergedActions[activity], entries...)
		}
		if current.TargetHost == "" {
			current.TargetHost = restored.TargetHost
		}
		current.ActionLog = mergedActions
		current.Links = append(append([]Link(nil), restored.Links...), current.Links...)
		taskMap[taskName] = current
	}
	return nil
}

// ReplaceReport restores an exact action-log prefix from a workflow boundary
// checkpoint. Unlike MergeReport, it intentionally discards every in-process
// entry, including logs from a failed task attempt that occurred after the
// selected boundary.
func ReplaceReport(content []byte) error {
	restored := map[string]TaskLog{}
	if err := json.Unmarshal(content, &restored); err != nil {
		return fmt.Errorf("failed to parse checkpoint action log: %w", err)
	}

	actionMu.Lock()
	defer actionMu.Unlock()
	taskMap = restored
	currentAttempt = 0
	currentTask = ""
	timeOfLastAction = time.Time{}
	streamCaptureBytes = make(map[string]int)
	streamCaptureTruncated = make(map[string]bool)
	errorReasonLogged = make(map[string]bool)
	return nil
}

func GetTimeOfLastAction() time.Time {
	actionMu.RLock()
	defer actionMu.RUnlock()
	return timeOfLastAction
}

// GetTaskContext exposes the current task/attempt context for other packages
// that need to annotate structured outputs (e.g., dry-run action logs).
func GetTaskContext() (task string, attempt int) {
	actionMu.RLock()
	defer actionMu.RUnlock()
	return currentTask, currentAttempt
}

func resetActionLogsForTest() {
	BeginWorkflow()
}
