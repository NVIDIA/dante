// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"encoding/json"
	"fmt"
	danteLog "github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"github.com/nvidia/dante/src/dante/tasks"
	checkoutnico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/source/checkout_nico_source/types"
	deploynico "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
	"gotest.tools/v3/assert"
	"os"
	"strings"
	"testing"
)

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
	conf.SSH.IPAddress = "rack-control.example"
	conf.Global.DSXWorkshop.Enabled = &visualizerEnabled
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
	assert.Equal(t, report["global"].TargetHost, "rack-control.example")
	assert.DeepEqual(t, report["global"].Links, []danteLog.Link{{
		Name: "DSX Workshop", URL: "http://127.0.0.1:8888/dsx-workshop/", Description: "DSX Workshop",
	}, {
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
