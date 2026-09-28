// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	danteLog "github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"github.com/nvidia/dante/src/dante/tasks"
	checkoutnico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/source/checkout_nico_source/types"
	deploynico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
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

type resultTask struct {
	name string
	run  func(tasks.WorkflowResults) (tasks.WorkflowResults, error)
}

func (t resultTask) GetName() string {
	return t.name
}

func (t resultTask) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	return t.run(r)
}

func TestPrepareWorkflowCursorRejectsNegativeNextTaskIndex(t *testing.T) {
	reportDir := t.TempDir()
	workflow := "test-workflow"
	todo := []tasks.TaskInvocation{{Name: "first-task"}, {Name: "second-task"}}
	hash, err := workflowInvocationHash(workflow, todo)
	assert.NilError(t, err)

	cursor := workflowCursor{
		SchemaVersion: workflowCursorSchemaVersion,
		Workflow:      workflow,
		WorkflowHash:  hash,
		Status:        "failed",
		NextTaskIndex: -1,
	}
	raw, err := json.Marshal(cursor)
	assert.NilError(t, err)
	assert.NilError(t, os.WriteFile(filepath.Join(reportDir, workflowCursorFileName), raw, 0o600))

	_, err = prepareWorkflowCursor(tasks.WorkflowConfig{
		ReportDir: reportDir,
		Resume:    true,
	}, workflow, todo)
	assert.ErrorContains(t, err, "outside workflow bounds")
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

func TestExecuteTasksResumeRestoresNicoResultsAndSuccessfulPrefix(t *testing.T) {
	reportDir := t.TempDir()
	exitOnSuggestion := false
	producerName := "test-checkpoint-producer"
	consumerName := "test-checkpoint-consumer"
	failConsumer := true
	consumerSawResult := false

	previousProducer, hadProducer := initFuncNames[producerName]
	previousConsumer, hadConsumer := initFuncNames[consumerName]
	initFuncNames[producerName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		return resultTask{name: producerName, run: func(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
			danteLog.Notice("producer durable history")
			r.DeployNico = &deploynico.Result{CheckoutNicoSource: &checkoutnico.Result{Revision: "checkpoint-revision", SourcePath: "/tmp/source"}}
			return r, nil
		}}, nil
	}
	initFuncNames[consumerName] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
		return resultTask{name: consumerName, run: func(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
			if failConsumer {
				danteLog.Error("consumer failed attempt")
				return r, fmt.Errorf("intentional consumer failure")
			}
			consumerSawResult = r.DeployNico != nil && r.DeployNico.CheckoutNicoSource != nil && r.DeployNico.CheckoutNicoSource.Revision == "checkpoint-revision"
			danteLog.Notice("consumer resumed successfully")
			return r, nil
		}}, nil
	}
	defer func() {
		if hadProducer {
			initFuncNames[producerName] = previousProducer
		} else {
			delete(initFuncNames, producerName)
		}
		if hadConsumer {
			initFuncNames[consumerName] = previousConsumer
		} else {
			delete(initFuncNames, consumerName)
		}
		stats.ResetProvider()
		_ = stats.RestoreSnapshot(nil)
	}()

	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		ReportDir:    reportDir,
		Workflows: tasks.WorkflowMap{
			"test-workflow": {{Name: producerName}, {Name: consumerName}},
		},
		Global: tasks.GlobalConfig{Environment: tasks.EnvironmentNoop, ExitOnSuggestion: &exitOnSuggestion},
	}

	_, err := executeTasks("test-workflow", conf)
	assert.ErrorContains(t, err, "failed to execute task "+consumerName)

	checkpoint, err := readWorkflowCheckpoint(reportDir, 1)
	assert.NilError(t, err)
	assert.Assert(t, checkpoint.Results.DeployNico != nil && checkpoint.Results.DeployNico.CheckoutNicoSource != nil)
	assert.Equal(t, checkpoint.Results.DeployNico.CheckoutNicoSource.Revision, "checkpoint-revision")
	_, err = os.Stat(workflowCheckpointPath(reportDir, 0))
	assert.NilError(t, err)
	_, err = os.Stat(workflowCheckpointPath(reportDir, 1))
	assert.NilError(t, err)
	_, err = os.Stat(workflowCheckpointPath(reportDir, 1) + ".tmp")
	assert.Assert(t, os.IsNotExist(err), "atomic checkpoint temp file should not remain after rename")

	// Resume models a new Dante process: live providers are empty, while the
	// selected boundary restores all persisted state. Enable the NICo UI only
	// for the resumed process so the restored checkpoint intentionally has no
	// global NICo UI link; executeTasks must re-register it after restoration.
	stats.ResetProvider()
	failConsumer = false
	conf.Resume = true
	visualizerEnabled := true
	nicoUIEnabled := true
	conf.Global.Visualizer = tasks.VisualizerConfig{
		Enabled: &visualizerEnabled,
		Host:    "0.0.0.0",
		Port:    8888,
		NICoUI: tasks.VisualizerNICoUIConfig{
			Enabled: &nicoUIEnabled,
			Path:    "/nico-ui/",
		},
	}
	results, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.Assert(t, consumerSawResult)
	assert.Assert(t, results.DeployNico != nil && results.DeployNico.CheckoutNicoSource != nil)

	var report map[string]danteLog.TaskLog
	assert.NilError(t, json.Unmarshal([]byte(danteLog.GetReport()), &report))
	allMessages := ""
	for _, taskLog := range report {
		for _, entries := range taskLog.ActionLog {
			for _, entry := range entries {
				allMessages += entry.Message + "\n"
			}
		}
	}
	assert.Equal(t, strings.Count(allMessages, "producer durable history"), 1)
	assert.Assert(t, !strings.Contains(allMessages, "consumer failed attempt"))
	assert.Assert(t, strings.Contains(allMessages, "consumer resumed successfully"))
	assert.DeepEqual(t, report["global"].Links, []danteLog.Link{{
		Name:        "NICo UI",
		URL:         "http://127.0.0.1:8888/nico-ui/",
		Description: "Incubating NICo operations UI backed by NICo APIs",
	}})

	for _, event := range tasklifecycle.Snapshot() {
		assert.Assert(t, event.State.State != "failed", "failed attempt leaked into restored lifecycle history")
	}

	metrics, err := stats.Export(context.Background())
	assert.NilError(t, err)
	assert.Assert(t, !strings.Contains(metrics, `"result": "error"`), "failed-attempt metric leaked into restored metric history")
}

func TestExecuteTasksResumeFromRewindsCompletedWorkflow(t *testing.T) {
	reportDir := t.TempDir()
	exitOnSuggestion := false
	names := []string{"test-rewind-first", "test-rewind-second", "test-rewind-third"}
	ran := []string{}
	cleanups := make([]func(), 0, len(names))
	for _, name := range names {
		name := name
		previous, existed := initFuncNames[name]
		initFuncNames[name] = func(conf tasks.WorkflowConfig) (tasks.Task, error) {
			return recordingTask{name: name, run: func() error {
				ran = append(ran, name)
				return nil
			}}, nil
		}
		cleanups = append(cleanups, func() {
			if existed {
				initFuncNames[name] = previous
			} else {
				delete(initFuncNames, name)
			}
		})
	}
	defer func() {
		for _, cleanup := range cleanups {
			cleanup()
		}
		stats.ResetProvider()
		_ = stats.RestoreSnapshot(nil)
	}()

	conf := tasks.WorkflowConfig{
		WorkflowName: "test-workflow",
		ReportDir:    reportDir,
		Workflows: tasks.WorkflowMap{
			"test-workflow": {{Name: names[0]}, {Name: names[1]}, {Name: names[2]}},
		},
		Global: tasks.GlobalConfig{Environment: tasks.EnvironmentNoop, ExitOnSuggestion: &exitOnSuggestion},
	}
	_, err := executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, ran, names)

	stats.ResetProvider()
	ran = nil
	conf.Resume = true
	conf.ResumeFrom = names[1]
	_, err = executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.DeepEqual(t, ran, names[1:])

	stats.ResetProvider()
	ran = nil
	conf.ResumeFrom = ""
	_, err = executeTasks("test-workflow", conf)
	assert.NilError(t, err)
	assert.Equal(t, len(ran), 0, "resuming a completed workflow without rewind should be a no-op")
}

func TestResolveTaskSelectorRequiresOccurrenceForRepeatedNames(t *testing.T) {
	todo := []tasks.TaskInvocation{{Name: "repeat"}, {Name: "middle"}, {Name: "repeat"}}
	_, err := resolveTaskSelector(todo, "repeat")
	assert.ErrorContains(t, err, "occurs 2 times")
	index, err := resolveTaskSelector(todo, "repeat#2")
	assert.NilError(t, err)
	assert.Equal(t, index, 2)
}

func TestWorkflowInvocationHashAllowsTaskConfigurationChanges(t *testing.T) {
	first, err := workflowInvocationHash("deploy", []tasks.TaskInvocation{{Name: "dummy", Config: map[string]any{"value": "before"}}})
	assert.NilError(t, err)
	second, err := workflowInvocationHash("deploy", []tasks.TaskInvocation{{Name: "dummy", Config: map[string]any{"value": "after"}}})
	assert.NilError(t, err)
	assert.Equal(t, first, second)
}

func TestPrepareWorkflowCursorRejectsMissingCorruptAndIncompatibleCheckpoints(t *testing.T) {
	workflow := "test-workflow"
	todo := []tasks.TaskInvocation{{Name: "first-task"}}
	hash, err := workflowInvocationHash(workflow, todo)
	assert.NilError(t, err)

	for _, test := range []struct {
		name       string
		checkpoint []byte
		want       string
	}{
		{name: "missing", want: "checkpoint does not exist"},
		{name: "corrupt", checkpoint: []byte(`{"schema_version":`), want: "failed to parse resume checkpoint"},
		{name: "incompatible", checkpoint: []byte(`{"schema_version":1,"workflow":"test-workflow","workflow_hash":"different","report_id":"REPORT","next_task_index":0,"action_log":{},"metrics":[]}`), want: "does not match the current workflow task list"},
	} {
		t.Run(test.name, func(t *testing.T) {
			reportDir := filepath.Join(t.TempDir(), "REPORT")
			assert.NilError(t, os.MkdirAll(reportDir, 0755))
			cursor := workflowCursor{
				SchemaVersion: workflowCursorSchemaVersion,
				Workflow:      workflow,
				WorkflowHash:  hash,
				ReportDir:     reportDir,
				Status:        "failed",
				FailedIndex:   0,
				NextTaskIndex: 0,
			}
			raw, marshalErr := json.Marshal(cursor)
			assert.NilError(t, marshalErr)
			assert.NilError(t, os.WriteFile(filepath.Join(reportDir, workflowCursorFileName), raw, 0644))
			if test.checkpoint != nil {
				assert.NilError(t, os.MkdirAll(filepath.Join(reportDir, workflowCheckpointsDirectory), 0755))
				assert.NilError(t, os.WriteFile(workflowCheckpointPath(reportDir, 0), test.checkpoint, 0644))
			}

			_, prepareErr := prepareWorkflowCursor(tasks.WorkflowConfig{ReportDir: reportDir, Resume: true}, workflow, todo)
			assert.ErrorContains(t, prepareErr, test.want)
		})
	}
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
