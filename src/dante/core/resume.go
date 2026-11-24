// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
)

const (
	workflowCursorFileName          = "workflow-cursor.json"
	workflowCursorSchemaVersion     = 2
	workflowCheckpointSchemaVersion = 1
	workflowCheckpointsDirectory    = "checkpoints"
)

type workflowCursor struct {
	SchemaVersion       int      `json:"schema_version"`
	Workflow            string   `json:"workflow"`
	WorkflowHash        string   `json:"workflow_hash"`
	ReportDir           string   `json:"report_dir"`
	Status              string   `json:"status"`
	LastSuccessfulIndex int      `json:"last_successful_index"`
	LastSuccessfulTask  string   `json:"last_successful_task,omitempty"`
	LastCompletedIndex  int      `json:"last_completed_index"`
	LastCompletedTask   string   `json:"last_completed_task,omitempty"`
	LastCompletion      string   `json:"last_completion,omitempty"`
	FailedIndex         int      `json:"failed_index"`
	FailedTask          string   `json:"failed_task,omitempty"`
	FailedError         string   `json:"failed_error,omitempty"`
	NextTaskIndex       int      `json:"next_task_index"`
	NextTask            string   `json:"next_task,omitempty"`
	TaskCompletions     []string `json:"task_completions,omitempty"`
	UpdatedAt           string   `json:"updated_at"`
}

type workflowCursorState struct {
	enabled  bool
	path     string
	cursor   workflowCursor
	restored *workflowCheckpoint
}

type workflowCheckpoint struct {
	SchemaVersion    int                   `json:"schema_version"`
	Workflow         string                `json:"workflow"`
	WorkflowHash     string                `json:"workflow_hash"`
	ReportID         string                `json:"report_id"`
	NextTaskIndex    int                   `json:"next_task_index"`
	Results          tasks.WorkflowResults `json:"results"`
	ActionLog        json.RawMessage       `json:"action_log"`
	LifecycleEvents  []tasklifecycle.Event `json:"lifecycle_events"`
	Metrics          json.RawMessage       `json:"metrics"`
	GlobalAttributes map[string]string     `json:"global_attributes,omitempty"`
	CreatedAt        string                `json:"created_at"`
}

func prepareWorkflowCursor(conf tasks.WorkflowConfig, workflow string, todo []tasks.TaskInvocation) (workflowCursorState, error) {
	if conf.ReportDir == "" {
		return workflowCursorState{}, nil
	}

	path := filepath.Join(conf.ReportDir, workflowCursorFileName)
	hash, err := workflowInvocationHash(workflow, todo)
	if err != nil {
		return workflowCursorState{}, err
	}

	cursor := newWorkflowCursor(workflow, hash, conf.ReportDir, todo)
	state := workflowCursorState{
		enabled: true,
		path:    path,
		cursor:  cursor,
	}
	if conf.Resume {
		loaded, err := readWorkflowCursor(path)
		if err != nil {
			return workflowCursorState{}, err
		}
		if loaded.Workflow != workflow {
			return workflowCursorState{}, fmt.Errorf("resume cursor workflow mismatch: cursor has %q, requested %q", loaded.Workflow, workflow)
		}
		if loaded.WorkflowHash != hash {
			return workflowCursorState{}, fmt.Errorf("resume cursor does not match the current workflow task list; rerun without --resume to start a new report")
		}
		resumeIndex := loaded.NextTaskIndex
		if strings.TrimSpace(conf.ResumeFrom) != "" {
			resumeIndex, err = resolveTaskSelector(todo, conf.ResumeFrom)
			if err != nil {
				return workflowCursorState{}, err
			}
		} else if loaded.Status == "completed" {
			resumeIndex = len(todo)
		}
		if resumeIndex < 0 || resumeIndex > len(todo) {
			return workflowCursorState{}, fmt.Errorf("resume checkpoint task index %d is outside workflow bounds 0..%d", resumeIndex, len(todo))
		}
		checkpoint, err := readWorkflowCheckpoint(conf.ReportDir, resumeIndex)
		if err != nil {
			return workflowCursorState{}, err
		}
		if err := validateWorkflowCheckpoint(checkpoint, workflow, hash, conf.ReportDir, resumeIndex); err != nil {
			return workflowCursorState{}, err
		}
		cursor = rewindWorkflowCursor(loaded, conf.ReportDir, todo, resumeIndex)
		state.cursor = cursor
		state.restored = &checkpoint
		return state, state.write()
	}

	if err := state.writeCheckpoint(0, tasks.WorkflowResults{}); err != nil {
		return workflowCursorState{}, err
	}
	return state, state.write()
}

func newWorkflowCursor(workflow, hash, reportDir string, todo []tasks.TaskInvocation) workflowCursor {
	return workflowCursor{
		SchemaVersion:       workflowCursorSchemaVersion,
		Workflow:            workflow,
		WorkflowHash:        hash,
		ReportDir:           reportDir,
		Status:              "running",
		LastSuccessfulIndex: -1,
		LastCompletedIndex:  -1,
		FailedIndex:         -1,
		NextTaskIndex:       0,
		NextTask:            taskNameAt(todo, 0),
		TaskCompletions:     make([]string, len(todo)),
		UpdatedAt:           nowCursorTime(),
	}
}

func readWorkflowCursor(path string) (workflowCursor, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return workflowCursor{}, fmt.Errorf("resume requested but workflow cursor does not exist: %s", path)
		}
		return workflowCursor{}, fmt.Errorf("failed to read workflow cursor %s: %w", path, err)
	}
	var cursor workflowCursor
	if err := json.Unmarshal(raw, &cursor); err != nil {
		return workflowCursor{}, fmt.Errorf("failed to parse workflow cursor %s: %w", path, err)
	}
	if cursor.SchemaVersion != workflowCursorSchemaVersion {
		return workflowCursor{}, fmt.Errorf("unsupported workflow cursor schema version %d in %s", cursor.SchemaVersion, path)
	}
	return cursor, nil
}

func workflowInvocationHash(workflow string, todo []tasks.TaskInvocation) (string, error) {
	payload := struct {
		Workflow string   `json:"workflow"`
		Tasks    []string `json:"tasks"`
	}{
		Workflow: workflow,
		Tasks:    make([]string, 0, len(todo)),
	}
	for _, invocation := range todo {
		payload.Tasks = append(payload.Tasks, invocation.Name)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("failed to marshal workflow cursor hash payload: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *workflowCursorState) resumeStartIndex() int {
	if !s.enabled {
		return 0
	}
	if s.cursor.NextTaskIndex < 0 {
		return 0
	}
	return s.cursor.NextTaskIndex
}

func (s *workflowCursorState) recordSuccess(index int, taskName string, todo []tasks.TaskInvocation, results tasks.WorkflowResults) error {
	if !s.enabled {
		return nil
	}
	if err := s.writeCheckpoint(index+1, results); err != nil {
		return err
	}
	s.cursor.Status = "running"
	s.cursor.LastSuccessfulIndex = index
	s.cursor.LastSuccessfulTask = taskName
	s.cursor.LastCompletedIndex = index
	s.cursor.LastCompletedTask = taskName
	s.cursor.LastCompletion = "success"
	s.cursor.ensureTaskCompletions(len(todo))
	s.cursor.TaskCompletions[index] = "success"
	s.cursor.FailedIndex = -1
	s.cursor.FailedTask = ""
	s.cursor.FailedError = ""
	s.cursor.NextTaskIndex = index + 1
	s.cursor.NextTask = taskNameAt(todo, s.cursor.NextTaskIndex)
	s.cursor.UpdatedAt = nowCursorTime()
	return s.write()
}

func (s *workflowCursorState) recordExpectedSkip(index int, taskName, reason string, todo []tasks.TaskInvocation, results tasks.WorkflowResults) error {
	if !s.enabled {
		return nil
	}
	if err := s.writeCheckpoint(index+1, results); err != nil {
		return err
	}
	s.cursor.Status = "running"
	s.cursor.LastCompletedIndex = index
	s.cursor.LastCompletedTask = taskName
	s.cursor.LastCompletion = "skipped: " + reason
	s.cursor.ensureTaskCompletions(len(todo))
	s.cursor.TaskCompletions[index] = "skipped"
	s.cursor.NextTaskIndex = index + 1
	s.cursor.NextTask = taskNameAt(todo, s.cursor.NextTaskIndex)
	s.cursor.UpdatedAt = nowCursorTime()
	return s.write()
}

func (c *workflowCursor) ensureTaskCompletions(taskCount int) {
	if taskCount <= len(c.TaskCompletions) {
		return
	}
	c.TaskCompletions = append(c.TaskCompletions, make([]string, taskCount-len(c.TaskCompletions))...)
}

func (s *workflowCursorState) recordFailure(index int, taskName string, err error, todo []tasks.TaskInvocation) error {
	if !s.enabled {
		return nil
	}
	s.cursor.Status = "failed"
	s.cursor.FailedIndex = index
	s.cursor.FailedTask = taskName
	if err != nil {
		s.cursor.FailedError = err.Error()
	}
	s.cursor.NextTaskIndex = index
	s.cursor.NextTask = taskNameAt(todo, index)
	s.cursor.UpdatedAt = nowCursorTime()
	return s.write()
}

func (s *workflowCursorState) recordCompleted(todo []tasks.TaskInvocation) error {
	if !s.enabled {
		return nil
	}
	s.cursor.Status = "completed"
	s.cursor.FailedIndex = -1
	s.cursor.FailedTask = ""
	s.cursor.FailedError = ""
	s.cursor.NextTaskIndex = len(todo)
	s.cursor.NextTask = ""
	s.cursor.UpdatedAt = nowCursorTime()
	return s.write()
}

func (s *workflowCursorState) restore() (tasks.WorkflowResults, error) {
	if s.restored == nil {
		if err := stats.RestoreSnapshot(nil); err != nil {
			return tasks.WorkflowResults{}, err
		}
		return tasks.WorkflowResults{}, nil
	}
	checkpoint := s.restored
	if err := log.ReplaceReport(checkpoint.ActionLog); err != nil {
		return tasks.WorkflowResults{}, err
	}
	tasklifecycle.Restore(checkpoint.LifecycleEvents)
	if err := stats.RestoreSnapshot(checkpoint.Metrics); err != nil {
		return tasks.WorkflowResults{}, err
	}
	stats.RestoreGlobalAttributes(checkpoint.GlobalAttributes)
	return checkpoint.Results, nil
}

func (s *workflowCursorState) writeCheckpoint(nextTaskIndex int, results tasks.WorkflowResults) error {
	if !s.enabled {
		return nil
	}
	metrics, err := stats.Export(context.Background())
	if err != nil {
		return fmt.Errorf("failed to snapshot workflow metrics at task boundary %d: %w", nextTaskIndex, err)
	}
	checkpoint := workflowCheckpoint{
		SchemaVersion:    workflowCheckpointSchemaVersion,
		Workflow:         s.cursor.Workflow,
		WorkflowHash:     s.cursor.WorkflowHash,
		ReportID:         filepath.Base(s.cursor.ReportDir),
		NextTaskIndex:    nextTaskIndex,
		Results:          results,
		ActionLog:        json.RawMessage(log.GetReport()),
		LifecycleEvents:  tasklifecycle.Snapshot(),
		Metrics:          json.RawMessage(metrics),
		GlobalAttributes: stats.SnapshotGlobalAttributes(),
		CreatedAt:        nowCursorTime(),
	}
	secrets.Collect(results)
	raw, err := json.MarshalIndent(checkpoint, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal workflow checkpoint %d: %w", nextTaskIndex, err)
	}
	raw, err = transformCheckpoint(raw, s.cursor.ReportDir, false, secrets.JSONSecretPaths(checkpoint))
	if err != nil {
		return fmt.Errorf("failed to protect checkpoint credentials: %w", err)
	}
	if err := utils.PrivateDir(s.cursor.ReportDir); err != nil {
		return err
	}
	path := workflowCheckpointPath(s.cursor.ReportDir, nextTaskIndex)
	if err := utils.WritePrivateFile(path, append(raw, '\n')); err != nil {
		return fmt.Errorf("failed to write private checkpoint: %w", err)
	}
	return nil
}

func readWorkflowCheckpoint(reportDir string, nextTaskIndex int) (workflowCheckpoint, error) {
	path := workflowCheckpointPath(reportDir, nextTaskIndex)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return workflowCheckpoint{}, fmt.Errorf("resume checkpoint does not exist for task boundary %d: %s", nextTaskIndex, path)
		}
		return workflowCheckpoint{}, fmt.Errorf("failed to read resume checkpoint %s: %w", path, err)
	}
	raw, err = transformCheckpoint(raw, reportDir, true)
	if err != nil {
		return workflowCheckpoint{}, fmt.Errorf("failed to parse resume checkpoint %s: %w", path, err)
	}
	var checkpoint workflowCheckpoint
	if err := json.Unmarshal(raw, &checkpoint); err != nil {
		return workflowCheckpoint{}, fmt.Errorf("failed to parse resume checkpoint %s: %w", path, err)
	}
	secrets.Collect(checkpoint.Results)
	return checkpoint, nil
}

func validateWorkflowCheckpoint(checkpoint workflowCheckpoint, workflow, hash, reportDir string, nextTaskIndex int) error {
	if checkpoint.SchemaVersion != workflowCheckpointSchemaVersion {
		return fmt.Errorf("unsupported workflow checkpoint schema version %d", checkpoint.SchemaVersion)
	}
	if checkpoint.Workflow != workflow {
		return fmt.Errorf("resume checkpoint workflow mismatch: checkpoint has %q, requested %q", checkpoint.Workflow, workflow)
	}
	if checkpoint.WorkflowHash != hash {
		return fmt.Errorf("resume checkpoint does not match the current workflow task list")
	}
	if checkpoint.ReportID != filepath.Base(reportDir) {
		return fmt.Errorf("resume checkpoint report mismatch: checkpoint has %q, selected report is %q", checkpoint.ReportID, filepath.Base(reportDir))
	}
	if checkpoint.NextTaskIndex != nextTaskIndex {
		return fmt.Errorf("resume checkpoint boundary mismatch: checkpoint has %d, selected boundary is %d", checkpoint.NextTaskIndex, nextTaskIndex)
	}
	if len(checkpoint.ActionLog) == 0 || len(checkpoint.Metrics) == 0 {
		return fmt.Errorf("resume checkpoint %d is incomplete", nextTaskIndex)
	}
	return nil
}

func workflowCheckpointPath(reportDir string, nextTaskIndex int) string {
	return filepath.Join(reportDir, workflowCheckpointsDirectory, fmt.Sprintf("%06d.json", nextTaskIndex))
}

func resolveTaskSelector(todo []tasks.TaskInvocation, selector string) (int, error) {
	selector = strings.TrimSpace(selector)
	if selector == "" {
		return 0, fmt.Errorf("resume task selector cannot be empty")
	}
	name := selector
	occurrence := 0
	if separator := strings.LastIndex(selector, "#"); separator >= 0 {
		name = strings.TrimSpace(selector[:separator])
		parsed, err := strconv.Atoi(strings.TrimSpace(selector[separator+1:]))
		if err != nil || parsed < 1 {
			return 0, fmt.Errorf("invalid resume task selector %q; occurrence must be a positive integer", selector)
		}
		occurrence = parsed
	}
	matches := make([]int, 0, 1)
	for index, invocation := range todo {
		if invocation.Name == name {
			matches = append(matches, index)
		}
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("resume task %q is not present in the workflow", name)
	}
	if occurrence == 0 {
		if len(matches) > 1 {
			return 0, fmt.Errorf("resume task %q occurs %d times; select an occurrence such as %s#2", name, len(matches), name)
		}
		return matches[0], nil
	}
	if occurrence > len(matches) {
		return 0, fmt.Errorf("resume task selector %q requests occurrence %d but the workflow contains %d", selector, occurrence, len(matches))
	}
	return matches[occurrence-1], nil
}

func rewindWorkflowCursor(cursor workflowCursor, reportDir string, todo []tasks.TaskInvocation, resumeIndex int) workflowCursor {
	cursor.ReportDir = reportDir
	cursor.Status = "running"
	cursor.FailedIndex = -1
	cursor.FailedTask = ""
	cursor.FailedError = ""
	cursor.NextTaskIndex = resumeIndex
	cursor.NextTask = taskNameAt(todo, resumeIndex)
	cursor.ensureTaskCompletions(len(todo))
	for index := resumeIndex; index < len(cursor.TaskCompletions); index++ {
		cursor.TaskCompletions[index] = ""
	}
	cursor.LastCompletedIndex = resumeIndex - 1
	cursor.LastCompletedTask = taskNameAt(todo, cursor.LastCompletedIndex)
	cursor.LastCompletion = ""
	if cursor.LastCompletedIndex >= 0 {
		cursor.LastCompletion = cursor.TaskCompletions[cursor.LastCompletedIndex]
	}
	cursor.LastSuccessfulIndex = -1
	cursor.LastSuccessfulTask = ""
	for index := resumeIndex - 1; index >= 0; index-- {
		if cursor.TaskCompletions[index] == "success" {
			cursor.LastSuccessfulIndex = index
			cursor.LastSuccessfulTask = taskNameAt(todo, index)
			break
		}
	}
	cursor.UpdatedAt = nowCursorTime()
	return cursor
}

func (s *workflowCursorState) write() error {
	if !s.enabled {
		return nil
	}
	raw, err := json.MarshalIndent(s.cursor, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal workflow cursor: %w", err)
	}
	raw, err = secrets.JSON(raw)
	if err != nil {
		return err
	}
	if err := utils.WritePrivateFile(s.path, append(raw, '\n')); err != nil {
		return fmt.Errorf("failed to write private workflow cursor: %w", err)
	}
	return nil
}

func taskNameAt(todo []tasks.TaskInvocation, index int) string {
	if index < 0 || index >= len(todo) {
		return ""
	}
	return todo[index].Name
}

func nowCursorTime() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
