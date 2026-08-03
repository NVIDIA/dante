// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/tasks"
)

const workflowCursorFileName = "workflow-cursor.json"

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
	enabled bool
	path    string
	cursor  workflowCursor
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
		cursor = loaded
		loadedStatus := cursor.Status
		cursor.ReportDir = conf.ReportDir
		cursor.Status = "running"
		cursor.UpdatedAt = nowCursorTime()
		if loadedStatus == "completed" {
			cursor.NextTaskIndex = len(todo)
		}
		if cursor.NextTaskIndex < 0 {
			cursor.NextTaskIndex = 0
		}
		if cursor.NextTaskIndex > len(todo) {
			cursor.NextTaskIndex = len(todo)
		}
		cursor.ensureTaskCompletions(len(todo))
		for index := 0; index < cursor.NextTaskIndex; index++ {
			if cursor.TaskCompletions[index] == "" {
				cursor.TaskCompletions[index] = "success"
			}
		}
		cursor.NextTask = taskNameAt(todo, cursor.NextTaskIndex)
	}

	state := workflowCursorState{
		enabled: true,
		path:    path,
		cursor:  cursor,
	}
	return state, state.write()
}

func newWorkflowCursor(workflow, hash, reportDir string, todo []tasks.TaskInvocation) workflowCursor {
	return workflowCursor{
		SchemaVersion:       1,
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
	if cursor.SchemaVersion != 1 {
		return workflowCursor{}, fmt.Errorf("unsupported workflow cursor schema version %d in %s", cursor.SchemaVersion, path)
	}
	return cursor, nil
}

func workflowInvocationHash(workflow string, todo []tasks.TaskInvocation) (string, error) {
	payload := struct {
		Workflow string                 `json:"workflow"`
		Tasks    []tasks.TaskInvocation `json:"tasks"`
	}{
		Workflow: workflow,
		Tasks:    todo,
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

func (s *workflowCursorState) recordSuccess(index int, taskName string, todo []tasks.TaskInvocation) error {
	if !s.enabled {
		return nil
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

func (s *workflowCursorState) recordExpectedSkip(index int, taskName, reason string, todo []tasks.TaskInvocation) error {
	if !s.enabled {
		return nil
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

func (s *workflowCursorState) completedState(index int) string {
	if !s.enabled || index < 0 || index >= len(s.cursor.TaskCompletions) {
		return ""
	}
	return s.cursor.TaskCompletions[index]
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

func (s *workflowCursorState) write() error {
	if !s.enabled {
		return nil
	}
	raw, err := json.MarshalIndent(s.cursor, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal workflow cursor: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return fmt.Errorf("failed to create workflow cursor directory: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0644); err != nil {
		return fmt.Errorf("failed to write workflow cursor temp file: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("failed to replace workflow cursor file: %w", err)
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
