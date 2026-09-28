// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package nemoclawmetrics bridges NemoClaw task artifacts and lifecycle events
// into Dante's generic stats provider. It deliberately scopes lifecycle metrics
// to known NemoClaw task names so shared workflow-engine events do not create
// unrelated stats for every Dante task.
package nemoclawmetrics

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
)

const (
	metricPrefix     = "nemoclaw"
	maxMetricNameLen = 240
)

// taskNames is intentionally explicit because lifecycle events are emitted by
// the shared workflow engine for every task. Add new NemoClaw task names here
// when their state should appear in the visualizer's stats.json.
var taskNames = map[string]struct{}{
	"provision-nemoclaw-vm":   {},
	"connect-nemoclaw-vm":     {},
	"deprovision-nemoclaw-vm": {},
	"deploy-openshell":        {},
	"destroy-openshell":       {},
	"deploy-ollama":           {},
	"destroy-ollama":          {},
	"deploy-vllm":             {},
	"destroy-vllm":            {},
	"deploy-nim":              {},
	"destroy-nim":             {},
	"deploy-nemoclaw":         {},
	"destroy-nemoclaw":        {},
	"deploy-nemohermes":       {},
	"destroy-nemohermes":      {},
	"validate-nemoclaw":       {},
	"agent-eval":              {},
	"validate-nemo-deep-code": {},
	"aiperf":                  {},
	"archive-nemoclaw-run":    {},
}

type taskOccurrence struct {
	Index int
}

var occurrences = struct {
	sync.Mutex
	next   map[string]int
	active map[string]taskOccurrence
}{
	next:   map[string]int{},
	active: map[string]taskOccurrence{},
}

// TaskState mirrors tasklifecycle.State without making callers outside this
// package import the lifecycle package. The duplication keeps the metrics API
// stable if the lifecycle publisher grows fields later.
type TaskState struct {
	State        string
	Status       string
	Attempt      int
	StartedAt    time.Time
	Duration     time.Duration
	Reason       string
	Error        string
	WorkflowName string
}

func init() {
	// Subscribe only to NemoClaw tasks. The workflow engine publishes lifecycle
	// states for every task, and widening this filter would change stats.json
	// for unrelated workflows.
	tasklifecycle.RegisterPublisher(IsTask, func(taskName string, state tasklifecycle.State) {
		PublishTaskState(taskName, TaskState{
			State:        state.State,
			Status:       state.Status,
			Attempt:      state.Attempt,
			StartedAt:    state.StartedAt,
			Duration:     state.Duration,
			Reason:       state.Reason,
			Error:        state.Error,
			WorkflowName: state.WorkflowName,
		})
	})
}

// PublishJSON publishes a NemoClaw task metrics JSON document into Dante's
// process-local stats provider so it is included in the workspace stats.json.
func PublishJSON(taskName string, payload []byte) error {
	payload = bytes.TrimSpace(payload)
	if len(payload) == 0 {
		return nil
	}

	var data any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if err := decoder.Decode(&data); err != nil {
		return fmt.Errorf("failed to parse NemoClaw metrics JSON: %w", err)
	}

	occurrence := currentOrBeginOccurrence(taskName)
	publishValue(context.Background(), taskName, data, occurrenceAttributes(occurrence)...)
	return nil
}

// IsTask reports whether taskName is part of the NemoClaw task family whose
// lifecycle state should be mirrored into nemoclaw_* metrics.
func IsTask(taskName string) bool {
	_, ok := taskNames[strings.TrimSpace(taskName)]
	return ok
}

// PublishTaskState converts workflow lifecycle state into the same flattened
// metrics shape as NemoClaw task artifacts. Unknown task names are ignored to
// prevent core lifecycle changes from affecting unrelated tasks' stats.
func PublishTaskState(taskName string, state TaskState) {
	taskName = strings.TrimSpace(taskName)
	if !IsTask(taskName) {
		return
	}
	payload := map[string]any{
		"dante_task_state": strings.TrimSpace(state.State),
	}
	if payload["dante_task_state"] == "" {
		payload["dante_task_state"] = "unknown"
	}
	if state.Status != "" {
		payload["status"] = strings.TrimSpace(state.Status)
	} else if isTerminalState(state) {
		payload["status"] = strings.TrimSpace(state.State)
	}
	if state.Attempt > 0 {
		payload["dante_attempt"] = state.Attempt
	}
	if !state.StartedAt.IsZero() {
		payload["dante_started_unix_ms"] = state.StartedAt.UnixMilli()
	}
	if state.Duration >= 0 {
		payload["dante_duration_ms"] = state.Duration.Milliseconds()
	}
	if state.Reason != "" {
		payload["dante_reason"] = state.Reason
	}
	if state.Error != "" {
		payload["dante_error"] = state.Error
	}
	if state.WorkflowName != "" {
		payload["dante_workflow"] = state.WorkflowName
	}
	occurrence := occurrenceForState(taskName, state)
	publishValue(context.Background(), taskName, payload, occurrenceAttributes(occurrence)...)
	if isTerminalState(state) {
		endOccurrence(taskName, occurrence)
	}
}

// PublishValue recursively publishes every scalar in value. Numeric and bool
// values become gauges; string/null values become info gauges with attributes.
func PublishValue(ctx context.Context, taskName string, value any) {
	publishValue(ctx, taskName, value)
}

func publishValue(ctx context.Context, taskName string, value any, attrs ...stats.Attribute) {
	taskName = strings.TrimSpace(taskName)
	if taskName == "" {
		taskName = "unknown"
	}
	metricAttrs := metricAttributes(taskName, "", attrs)
	stats.NewGauge(metricName(taskName, "metrics_published"),
		stats.WithDescription("NemoClaw metrics artifact was published to Dante stats.json")).
		Record(ctx, 1, metricAttrs...)
	walk(ctx, taskName, "", value, attrs...)
}

func walk(ctx context.Context, taskName, path string, value any, attrs ...stats.Attribute) {
	if path != "" && isSensitivePath(path) {
		recordInfo(ctx, taskName, path, "<redacted>", attrs...)
		return
	}
	switch typed := value.(type) {
	case map[string]any:
		if len(typed) == 0 {
			recordInfo(ctx, taskName, path, "{}", attrs...)
			return
		}
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walk(ctx, taskName, joinPath(path, key), typed[key], attrs...)
		}
	case []any:
		if len(typed) == 0 {
			recordInfo(ctx, taskName, path, "[]", attrs...)
			return
		}
		for i, item := range typed {
			walk(ctx, taskName, joinPath(path, strconv.Itoa(i)), item, attrs...)
		}
	case json.Number:
		value, err := typed.Float64()
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			recordInfo(ctx, taskName, path, typed.String(), attrs...)
			return
		}
		recordGauge(ctx, taskName, path, value, attrs...)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			recordInfo(ctx, taskName, path, fmt.Sprintf("%v", typed), attrs...)
			return
		}
		recordGauge(ctx, taskName, path, typed, attrs...)
	case float32:
		value := float64(typed)
		if math.IsNaN(value) || math.IsInf(value, 0) {
			recordInfo(ctx, taskName, path, fmt.Sprintf("%v", typed), attrs...)
			return
		}
		recordGauge(ctx, taskName, path, value, attrs...)
	case int:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case int8:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case int16:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case int32:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case int64:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case uint:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case uint8:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case uint16:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case uint32:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case uint64:
		recordGauge(ctx, taskName, path, float64(typed), attrs...)
	case bool:
		if typed {
			recordGauge(ctx, taskName, path, 1, attrs...)
		} else {
			recordGauge(ctx, taskName, path, 0, attrs...)
		}
	case string:
		recordInfo(ctx, taskName, path, sanitizeValue(path, typed), attrs...)
	case nil:
		recordInfo(ctx, taskName, path, "null", attrs...)
	default:
		recordInfo(ctx, taskName, path, sanitizeValue(path, fmt.Sprintf("%v", typed)), attrs...)
	}
}

func recordGauge(ctx context.Context, taskName, path string, value float64, attrs ...stats.Attribute) {
	if path == "" {
		path = "value"
	}
	stats.NewGauge(metricName(taskName, path),
		stats.WithDescription("NemoClaw task metric: "+path),
		stats.WithUnits(unitForPath(path))).
		Record(ctx, value, metricAttributes(taskName, path, attrs)...)
}

func recordInfo(ctx context.Context, taskName, path, value string, attrs ...stats.Attribute) {
	if path == "" {
		path = "value"
	}
	metricAttrs := metricAttributes(taskName, path, attrs)
	metricAttrs = append(metricAttrs, stats.Attribute{Key: "value", Value: truncateAttribute(value)})
	stats.NewGauge(metricName(taskName, path+"_info"),
		stats.WithDescription("NemoClaw task metric metadata: "+path)).
		Record(ctx, 1, metricAttrs...)
}

func metricAttributes(taskName, path string, attrs []stats.Attribute) []stats.Attribute {
	out := make([]stats.Attribute, 0, len(attrs)+2)
	out = append(out, stats.Attribute{Key: "task", Value: taskName})
	if path != "" {
		out = append(out, stats.Attribute{Key: "path", Value: path})
	}
	out = append(out, attrs...)
	return out
}

// occurrenceForState starts a fresh occurrence through beginOccurrence when
// isStartState marks the state as a run start, while other states reuse the
// current occurrence through currentOrBeginOccurrence.
func occurrenceForState(taskName string, state TaskState) taskOccurrence {
	if isStartState(state) {
		return beginOccurrence(taskName)
	}
	return currentOrBeginOccurrence(taskName)
}

func beginOccurrence(taskName string) taskOccurrence {
	taskName = normalizedTaskName(taskName)

	occurrences.Lock()
	defer occurrences.Unlock()

	occurrences.next[taskName]++
	occurrence := taskOccurrence{Index: occurrences.next[taskName]}
	occurrences.active[taskName] = occurrence
	return occurrence
}

func currentOrBeginOccurrence(taskName string) taskOccurrence {
	taskName = normalizedTaskName(taskName)

	occurrences.Lock()
	defer occurrences.Unlock()

	if occurrence, ok := occurrences.active[taskName]; ok {
		return occurrence
	}

	occurrences.next[taskName]++
	occurrence := taskOccurrence{Index: occurrences.next[taskName]}
	occurrences.active[taskName] = occurrence
	return occurrence
}

func endOccurrence(taskName string, occurrence taskOccurrence) {
	taskName = normalizedTaskName(taskName)

	occurrences.Lock()
	defer occurrences.Unlock()

	if active, ok := occurrences.active[taskName]; ok && active.Index == occurrence.Index {
		delete(occurrences.active, taskName)
	}
}

func occurrenceAttributes(occurrence taskOccurrence) []stats.Attribute {
	if occurrence.Index <= 0 {
		return nil
	}
	return []stats.Attribute{
		{Key: "task_occurrence", Value: occurrence.Index},
	}
}

func isStartState(state TaskState) bool {
	return strings.TrimSpace(state.State) == "running"
}

func isTerminalState(state TaskState) bool {
	switch strings.TrimSpace(state.State) {
	case "success", "failed", "skipped":
		return true
	}
	switch strings.TrimSpace(state.Status) {
	case "success", "failed", "skipped":
		return true
	default:
		return false
	}
}

func normalizedTaskName(taskName string) string {
	taskName = strings.TrimSpace(taskName)
	if taskName == "" {
		return "unknown"
	}
	return taskName
}

func resetOccurrencesForTest() {
	occurrences.Lock()
	defer occurrences.Unlock()

	occurrences.next = map[string]int{}
	occurrences.active = map[string]taskOccurrence{}
}

func joinPath(parent, child string) string {
	child = strings.TrimSpace(child)
	if parent == "" {
		return child
	}
	if child == "" {
		return parent
	}
	return parent + "." + child
}

func metricName(taskName, path string) string {
	name := metricPrefix + "_" + sanitizeName(taskName) + "_" + sanitizeName(path)
	if len(name) <= maxMetricNameLen {
		return name
	}
	hash := sha256.Sum256([]byte(name))
	suffix := hex.EncodeToString(hash[:])[:12]
	limit := maxMetricNameLen - len(suffix) - 1
	return strings.TrimRight(name[:limit], "_") + "_" + suffix
}

func sanitizeName(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	lastUnderscore := false
	for _, r := range value {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			b.WriteByte('_')
			lastUnderscore = true
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "value"
	}
	return out
}

func unitForPath(path string) string {
	sanitized := sanitizeName(path)
	switch {
	case strings.HasSuffix(sanitized, "_ms") || strings.Contains(sanitized, "_duration_ms") || strings.Contains(sanitized, "_latency_ms"):
		return "ms"
	case strings.Contains(sanitized, "tokens_per_second"):
		return "tokens/s"
	case strings.Contains(sanitized, "bytes"):
		return "bytes"
	default:
		return ""
	}
}

func sanitizeValue(path, value string) string {
	if isSensitivePath(path) {
		return "<redacted>"
	}
	return value
}

func isSensitivePath(path string) bool {
	path = sanitizeName(splitCamelCase(path))
	if path == "openclaw_token_extracted" {
		return false
	}
	for _, part := range []string{"api_key", "token", "password", "secret", "credential", "credentials"} {
		if hasNameSegment(path, part) {
			return true
		}
	}
	return false
}

func splitCamelCase(value string) string {
	runes := []rune(value)
	if len(runes) == 0 {
		return value
	}

	var out strings.Builder
	for i, r := range runes {
		if i > 0 {
			prev := runes[i-1]
			hasNext := i+1 < len(runes)
			var next rune
			if hasNext {
				next = runes[i+1]
			}
			if unicode.IsUpper(r) && (unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && hasNext && unicode.IsLower(next))) {
				out.WriteByte('_')
			}
		}
		out.WriteRune(r)
	}
	return out.String()
}

func hasNameSegment(path, segment string) bool {
	return path == segment ||
		strings.HasPrefix(path, segment+"_") ||
		strings.HasSuffix(path, "_"+segment) ||
		strings.Contains(path, "_"+segment+"_")
}

func truncateAttribute(value string) string {
	const maxLen = 2048
	if len(value) <= maxLen {
		return value
	}
	return value[:maxLen] + "...<truncated>"
}
