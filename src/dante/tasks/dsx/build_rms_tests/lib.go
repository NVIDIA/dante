// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package build_rms_tests

import (
	"context"

	"github.com/nvidia/dante/src/dante/pkg/dsx/rms_test"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/build_rms_tests/types"
)

const (
	TaskName    = "build-rms-tests"
	Description = "Stages the embedded RMS test runtime and builds RMS from a pinned checkout"
)

type stackBuilder interface {
	Build(context.Context, rms_test.Request) (rms_test.BuildResult, error)
}

// Task stages the embedded test runtime and builds the RMS service image.
type Task struct {
	conf         types.Config
	client       stackBuilder
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (tasks.Task, error) {
	return Task{conf: conf.Tasks.BuildRmsTests, client: rms_test.NewClient(), workflowConf: conf}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("build-rms-tests skipped")
		return results, nil
	}
	result, err := t.client.Build(context.Background(), rms_test.Request{
		ImageRegistry:   t.conf.ImageRegistry.WithDefaults(t.workflowConf.ImageRegistryDefaults()),
		DanteSourcePath: t.conf.DanteSourcePath, DeviceSourcePath: t.conf.DeviceSourcePath, DeviceRevision: t.conf.DeviceRevision, Platform: t.conf.Platform,
		RuntimeDir:  t.conf.RuntimeDir,
		RMSPath:     t.conf.RMSPath,
		RMSRevision: t.conf.RMSRevision,
		RackProfile: t.conf.RackProfile,
		RackIndex:   t.conf.RackIndex,
		RackLabel:   t.conf.RackLabel,
		RackName:    t.conf.RackName,
		RackID:      t.conf.RackID,
		ProjectName: t.conf.ComposeProject,
		OutputDir:   t.conf.OutputDir,
		Timeout:     t.conf.Timeout,
	})
	results.BuildRmsTests = &types.Result{
		Executed:        result.Executed,
		Built:           result.Built,
		RuntimeSHA256:   result.RuntimeSHA256,
		RMSRevision:     result.RMSRevision,
		ProcedureSHA256: result.ProcedureSHA256,
		ConfigSHA256:    result.ConfigSHA256,
		RuntimeManifest: result.RuntimeManifest,
		BuildLog:        result.BuildLog,
	}
	return results, err
}
