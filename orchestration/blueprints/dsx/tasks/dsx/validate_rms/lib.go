// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_rms

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/validate_rms/types"
)

const (
	TaskName    = "validate-rms"
	Description = "Validates RMS northbound APIs for VR NVL72"
)

type rmsTestsClient interface {
	Run(context.Context, rms_test.Request) (rms_test.Result, error)
}

// Task runs RMS tests against a fresh RMS stack.
type Task struct {
	conf         types.Config
	client       rmsTestsClient
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{
		conf:         conf.Tasks.ValidateRms,
		client:       rms_test.NewClient(),
		workflowConf: conf,
	}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.workflowConf.Global.Environment == tasks.EnvironmentMicrok8s {
		result, err := t.runMicroK8s(results)
		results.ValidateRms = result
		return results, err
	}
	result, err := t.Execute()
	results.ValidateRms = result
	return results, err
}

func (t Task) runMicroK8s(results tasks.WorkflowResults) (*types.Result, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return &types.Result{}, nil
	}
	if results.DeployRms == nil {
		return nil, fmt.Errorf("validate-rms requires a deploy-rms result in MicroK8s")
	}
	if results.DeployRmsTests == nil {
		return nil, fmt.Errorf("validate-rms requires a deploy-rms-tests result in MicroK8s")
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return nil, fmt.Errorf("connect to RMS MicroK8s host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return nil, err
	}
	request := t.request()
	request.RMSRevision = results.DeployRms.Revision
	runResult, err := rms_test.NewMicroK8sClient(connection.Client).Run(context.Background(), rms_test.MicroK8sRequest{
		Request:        request,
		RuntimeSHA256:  results.DeployRmsTests.RuntimeSHA256,
		DeviceRevision: results.DeployRmsTests.DeviceRevision,
		RMSImage:       results.DeployRms.Image,
		DeviceImage:    results.DeployRmsTests.DeviceImage,
		RunnerImage:    results.DeployRmsTests.RunnerImage,
		Namespace:      t.conf.Namespace,
	})
	return mapResult(runResult), err
}

// Execute runs the selected procedure once and returns its grouped report.
func (t Task) Execute() (*types.Result, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return &types.Result{}, nil
	}

	runResult, err := t.client.Run(context.Background(), t.request())
	return mapResult(runResult), err
}

func (t Task) request() rms_test.Request {
	return rms_test.Request{
		ImageRegistry: t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults()),
		RuntimeDir:    t.conf.RuntimeDir,
		RMSPath:       t.conf.RMSPath,
		RMSRevision:   t.conf.RMSRevision,
		RackProfile:   t.conf.RackProfile,
		RackIndex:     t.conf.RackIndex,
		RackLabel:     t.conf.RackLabel,
		RackName:      t.conf.RackName,
		RackID:        t.conf.RackID,
		ProjectName:   t.conf.ComposeProject,
		OutputDir:     t.conf.OutputDir,
		Timeout:       t.conf.Timeout,
		TestGroup:     t.conf.TestGroup,
	}
}

func mapResult(source rms_test.Result) *types.Result {
	return &types.Result{
		Executed:               source.Executed,
		Passed:                 source.Passed,
		TestGroup:              source.TestGroup,
		TotalTestGroups:        source.TotalTestGroups,
		TotalProcedureSections: source.TotalProcedureSections,
		TotalTestSteps:         source.TotalTestSteps,
		PassedTests:            source.PassedTests,
		FailedTests:            source.FailedTests,
		SkippedTests:           source.SkippedTests,
		NotRunTests:            source.NotRunTests,
		TestGroups:             mapTestGroups(source.TestGroups),
		RuntimeSHA256:          source.RuntimeSHA256,
		RMSRevision:            source.RMSRevision,
		DeviceRevision:         source.DeviceRevision,
		RMSImage:               source.RMSImage,
		DeviceImage:            source.DeviceImage,
		RunnerImage:            source.RunnerImage,
		ProcedurePath:          source.ProcedurePath,
		ProcedureSHA256:        source.ProcedureSHA256,
		ConfigPath:             source.ConfigPath,
		ConfigSHA256:           source.ConfigSHA256,
		ComposeLog:             source.ComposeLog,
		DiagnosticsLog:         source.DiagnosticsLog,
	}
}

func mapTestGroups(source []rms_test.TestGroupResult) []types.TestGroupResult {
	testGroups := make([]types.TestGroupResult, 0, len(source))
	for _, sourceTestGroup := range source {
		testSteps := make([]types.TestStepResult, 0, len(sourceTestGroup.TestSteps))
		for _, sourceTestStep := range sourceTestGroup.TestSteps {
			testSteps = append(testSteps, types.TestStepResult{
				Number:        sourceTestStep.Number,
				SectionNumber: sourceTestStep.SectionNumber,
				SectionLabel:  sourceTestStep.SectionLabel,
				Action:        sourceTestStep.Action,
				Label:         sourceTestStep.Label,
				Description:   sourceTestStep.Description,
				RMSInstance:   sourceTestStep.RMSInstance,
				Parallel:      sourceTestStep.Parallel,
				Setup:         sourceTestStep.Setup,
				Status:        string(sourceTestStep.Status),
				Passed:        sourceTestStep.Passed,
				Skipped:       sourceTestStep.Skipped,
				DurationMS:    sourceTestStep.DurationMS,
				Message:       sourceTestStep.Message,
			})
		}
		testGroups = append(testGroups, types.TestGroupResult{
			ID:             sourceTestGroup.ID,
			Label:          sourceTestGroup.Label,
			Description:    sourceTestGroup.Description,
			Scope:          sourceTestGroup.Scope,
			RMSInstance:    sourceTestGroup.RMSInstance,
			Status:         string(sourceTestGroup.Status),
			TotalTestSteps: sourceTestGroup.TotalTestSteps,
			PassedTests:    sourceTestGroup.PassedTests,
			FailedTests:    sourceTestGroup.FailedTests,
			SkippedTests:   sourceTestGroup.SkippedTests,
			NotRunTests:    sourceTestGroup.NotRunTests,
			TestSteps:      testSteps,
		})
	}
	return testGroups
}
