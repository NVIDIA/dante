// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	danteLog "github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	"gotest.tools/v3/assert"
)

type preinitVisibleTask struct {
	name string
}

func (t preinitVisibleTask) GetName() string {
	return t.name
}

func (t preinitVisibleTask) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	return r, nil
}

type recordingTask struct {
	name string
	run  func() error
}

func TestPrepareWorkflowCursorNormalizesNegativeNextTaskIndex(t *testing.T) {
	reportDir := t.TempDir()
	workflow := "test-workflow"
	todo := []tasks.TaskInvocation{{Name: "first-task"}, {Name: "second-task"}}
	hash, err := workflowInvocationHash(workflow, todo)
	assert.NilError(t, err)

	cursor := workflowCursor{
		SchemaVersion: 1,
		Workflow:      workflow,
		WorkflowHash:  hash,
		Status:        "failed",
		NextTaskIndex: -1,
	}
	raw, err := json.Marshal(cursor)
	assert.NilError(t, err)
	assert.NilError(t, os.WriteFile(filepath.Join(reportDir, workflowCursorFileName), raw, 0o600))

	state, err := prepareWorkflowCursor(tasks.WorkflowConfig{
		ReportDir: reportDir,
		Resume:    true,
	}, workflow, todo)
	assert.NilError(t, err)
	assert.Equal(t, state.cursor.NextTaskIndex, 0)
	assert.Equal(t, state.cursor.NextTask, "first-task")
}

func (t recordingTask) GetName() string {
	return t.name
}

func (t recordingTask) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.run == nil {
		return r, nil
	}
	return r, t.run()
}

func TestExecuteTasksRegistersWorkflowTasksBeforeInit(t *testing.T) {
	taskName := "test-preinit-visible-task"
	previousInit, hadPreviousInit := initFuncNames[taskName]
	initFuncNames[taskName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		report := map[string]danteLog.TaskLog{}
		err := json.Unmarshal([]byte(danteLog.GetReport()), &report)
		assert.NilError(t, err)
		_, ok := report[taskName]
		assert.Assert(t, ok, "expected task to be visible in report before task init completed")
		return preinitVisibleTask{name: taskName}, nil
	}
	defer func() {
		if hadPreviousInit {
			initFuncNames[taskName] = previousInit
		} else {
			delete(initFuncNames, taskName)
		}
	}()

	exitOnSuggestion := false
	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{Name: taskName},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)
}

func TestExecuteTasksLogsSuccessfulTaskDuration(t *testing.T) {
	taskName := "test-success-duration-task"
	previousInit, hadPreviousInit := initFuncNames[taskName]
	initFuncNames[taskName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		return preinitVisibleTask{name: taskName}, nil
	}
	defer func() {
		if hadPreviousInit {
			initFuncNames[taskName] = previousInit
		} else {
			delete(initFuncNames, taskName)
		}
	}()

	exitOnSuggestion := false
	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{Name: taskName},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)

	report := map[string]danteLog.TaskLog{}
	err = json.Unmarshal([]byte(danteLog.GetReport()), &report)
	assert.NilError(t, err)

	taskLogs, ok := report[taskName]
	assert.Assert(t, ok)
	found := false
	for _, entry := range taskLogs.ActionLog["executeTasks"] {
		if strings.Contains(entry.Message, "Task "+taskName+" completed successfully in ") {
			found = true
			break
		}
	}
	assert.Assert(t, found, "expected successful task log to include task duration")
}

func TestExecuteTasksAppliesWorkflowInvocationConfigOverrides(t *testing.T) {
	taskName := "deploy-nemoclaw"
	previousInit, hadPreviousInit := initFuncNames[taskName]
	seenProviders := []string{}
	initFuncNames[taskName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		seenProviders = append(seenProviders, conf.Tasks.DeployNemoclaw.InferenceProvider)
		return preinitVisibleTask{name: taskName}, nil
	}
	defer func() {
		if hadPreviousInit {
			initFuncNames[taskName] = previousInit
		} else {
			delete(initFuncNames, taskName)
		}
	}()

	exitOnSuggestion := false
	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{
					Name: taskName,
					Config: map[string]any{
						"inference_provider": "ollama",
					},
				},
				{
					Name: taskName,
					Config: map[string]any{
						"inference_provider": "vllm",
					},
				},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, seenProviders, []string{"ollama", "vllm"})
}

func TestExecuteTasksResumesFromWorkflowCursor(t *testing.T) {
	reportDir := t.TempDir()
	exitOnSuggestion := false
	firstTask := "test-resume-first"
	failingTask := "test-resume-failing"
	thirdTask := "test-resume-third"
	failSecondTask := true
	ran := []string{}

	registerTestTask := func(name string, run func() error) func() {
		previousInit, hadPreviousInit := initFuncNames[name]
		initFuncNames[name] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
			return recordingTask{
				name: name,
				run: func() error {
					ran = append(ran, name)
					if run == nil {
						return nil
					}
					return run()
				},
			}, nil
		}
		return func() {
			if hadPreviousInit {
				initFuncNames[name] = previousInit
			} else {
				delete(initFuncNames, name)
			}
		}
	}

	cleanups := []func(){
		registerTestTask(firstTask, nil),
		registerTestTask(failingTask, func() error {
			if failSecondTask {
				return fmt.Errorf("intentional failure")
			}
			return nil
		}),
		registerTestTask(thirdTask, nil),
	}
	defer func() {
		for _, cleanup := range cleanups {
			cleanup()
		}
	}()

	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		ReportDir:    reportDir,
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{Name: firstTask},
				{Name: failingTask},
				{Name: thirdTask},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.ErrorContains(t, err, "failed to execute task "+failingTask+" - aborting")
	assert.DeepEqual(t, ran, []string{firstTask, failingTask})

	cursorPath := filepath.Join(reportDir, workflowCursorFileName)
	raw, err := os.ReadFile(cursorPath)
	assert.NilError(t, err)
	var cursor workflowCursor
	assert.NilError(t, json.Unmarshal(raw, &cursor))
	assert.Equal(t, cursor.Status, "failed")
	assert.Equal(t, cursor.LastSuccessfulIndex, 0)
	assert.Equal(t, cursor.NextTaskIndex, 1)
	assert.Equal(t, cursor.NextTask, failingTask)
	assert.DeepEqual(t, cursor.TaskCompletions, []string{"success", "", ""})

	failSecondTask = false
	ran = []string{}
	conf.Resume = true
	_, err = executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, ran, []string{failingTask, thirdTask})

	raw, err = os.ReadFile(cursorPath)
	assert.NilError(t, err)
	assert.NilError(t, json.Unmarshal(raw, &cursor))
	assert.Equal(t, cursor.Status, "completed")
	assert.Equal(t, cursor.LastSuccessfulIndex, 2)
	assert.Equal(t, cursor.NextTaskIndex, 3)
	assert.DeepEqual(t, cursor.TaskCompletions, []string{"success", "success", "success"})
}

func TestExecuteTasksResumeCursorUsesTaskIndexForRepeatedTasks(t *testing.T) {
	reportDir := t.TempDir()
	exitOnSuggestion := false
	taskName := "test-resume-repeated"
	failSecondOccurrence := true
	ran := []int{}
	initCount := 0

	previousInit, hadPreviousInit := initFuncNames[taskName]
	initFuncNames[taskName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		initCount++
		occurrence := initCount
		return recordingTask{
			name: taskName,
			run: func() error {
				ran = append(ran, occurrence)
				if occurrence == 2 && failSecondOccurrence {
					return fmt.Errorf("second occurrence failed")
				}
				return nil
			},
		}, nil
	}
	defer func() {
		if hadPreviousInit {
			initFuncNames[taskName] = previousInit
		} else {
			delete(initFuncNames, taskName)
		}
	}()

	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		ReportDir:    reportDir,
		Workflows: tasks.WorkflowMap{
			"test-workflow": {
				{Name: taskName},
				{Name: taskName},
			},
		},
		Global: tasks.GlobalConfig{
			Environment:      tasks.EnvironmentNoop,
			ExitOnSuggestion: &exitOnSuggestion,
		},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.ErrorContains(t, err, "failed to execute task "+taskName+" - aborting")
	assert.DeepEqual(t, ran, []int{1, 2})

	raw, err := os.ReadFile(filepath.Join(reportDir, workflowCursorFileName))
	assert.NilError(t, err)
	var cursor workflowCursor
	assert.NilError(t, json.Unmarshal(raw, &cursor))
	assert.Equal(t, cursor.NextTaskIndex, 1)

	failSecondOccurrence = false
	ran = []int{}
	initCount = 0
	conf.Resume = true
	_, err = executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, ran, []int{2})
}

func TestWorkflowTaskNamesUsesNamedWorkflowWithRepeatedTasks(t *testing.T) {
	conf := tasks.WorkflowConfig{
		Workflow: []string{"legacy-task"},
		Workflows: tasks.WorkflowMap{
			"deploy-nemoclaw-all": {
				{Name: "connect-nemoclaw-vm"},
				{Name: "deploy-nemoclaw"},
				{Name: "aiperf"},
				{Name: "destroy-nemoclaw"},
				{Name: "deploy-nemoclaw"},
				{Name: "aiperf"},
				{Name: "destroy-nemoclaw"},
				{Name: "deploy-nemoclaw"},
			},
		},
	}

	got := workflowTaskNames(conf, "deploy-nemoclaw-all")
	assert.DeepEqual(t, got, []string{
		"connect-nemoclaw-vm",
		"deploy-nemoclaw",
		"aiperf",
		"destroy-nemoclaw",
		"deploy-nemoclaw",
		"aiperf",
		"destroy-nemoclaw",
		"deploy-nemoclaw",
	})
}
