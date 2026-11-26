// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_application

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_application/types"
	"github.com/nvidia/dante/src/dante/tasks/validate_kas"
	kastypes "github.com/nvidia/dante/src/dante/tasks/validate_kas/types"
)

const (
	TaskName    = "validate-application"
	Description = "Validate application (delegates to KAS)"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: conf,
		conf:         conf.Tasks.ValidateApplication,
		clients:      conf.Clients(),
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentNVCF:
	case tasks.EnvironmentNVCFBYOC:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentMicrok8s:
	default:
		t.conf.Skip = true
		log.Notice("ValidateApplication not implemented for environment", "env", conf.Global.Environment)
		return t, nil
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: ValidateApplication skipped")
		return r, nil
	}

	switch t.conf.Application {
	case "", "kas":
		return t.delegateToKas(r)
	default:
		return r, fmt.Errorf("unsupported application type: %s", t.conf.Application)
	}
}

// delegateToKas maps the validate-application KAS config to the new validate-kas task
func (t Task) delegateToKas(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	log.Notice("NOTE: The 'application: kas' field in validate-application is deprecated.")
	log.Notice("Please update your workflow to use the 'validate-kas' task instead.")
	log.Notice("Example migration:")
	log.Notice("  tasks:")
	log.Notice("    validate-kas:")
	log.Notice("      frame_capture:")
	log.Notice("        capture_frame: true")
	log.Notice("        capture_browsers:")
	log.Notice("          - \"chromium\"")
	log.Notice("      latency:")
	log.Notice("        measure: true")
	log.Notice("        samples: 10")

	// Map the config from validate-application to validate-kas
	mappedConfig := t.workflowConf
	mappedConfig.Tasks.ValidateKas = kastypes.Config{
		FrameCapture: kastypes.FrameCaptureConfig{
			SkipInstall:              t.conf.KAS.FrameCapture.SkipInstall,
			ClientID:                 t.conf.KAS.FrameCapture.ClientID,
			OutputDir:                t.conf.KAS.FrameCapture.OutputDir,
			CaptureFrame:             t.conf.KAS.FrameCapture.CaptureFrame,
			CaptureDelay:             t.conf.KAS.FrameCapture.CaptureDelay,
			BakeDelay:                t.conf.KAS.FrameCapture.BakeDelay,
			CaptureBrowsers:          t.conf.KAS.FrameCapture.CaptureBrowsers,
			CompareToGolden:          t.conf.KAS.FrameCapture.CompareToGolden,
			CompareTolerance:         t.conf.KAS.FrameCapture.CompareTolerance,
			FreqCompareTolerance:     t.conf.KAS.FrameCapture.FreqCompareTolerance,
			GoldenPath:               t.conf.KAS.FrameCapture.GoldenPath,
			SceneURL:                 t.conf.KAS.FrameCapture.SceneURL,
			CollectSceneStats:        t.conf.KAS.FrameCapture.CollectSceneStats,
			CollectSceneStatsTimeout: t.conf.KAS.FrameCapture.CollectSceneStatsTimeout,
			KitLogFile:               t.conf.KAS.FrameCapture.KitLogFile,
		},
		Latency: kastypes.LatencyConfig{
			Measure:   t.conf.KAS.Latency.Measure,
			Threshold: t.conf.KAS.Latency.Threshold,
			Samples:   t.conf.KAS.Latency.Samples,
		},
		Debug: kastypes.DebugConfig{
			Commands: t.conf.KAS.Debug.Commands,
		},
		Skip: t.conf.Skip,
	}

	// Initialize and run the validate-kas task
	task, err := validate_kas.InitTask(mappedConfig)
	if err != nil {
		return r, fmt.Errorf("failed to init validate-kas task: %w", err)
	}

	return task.Run(r)
}

func (t Task) GetName() string {
	return TaskName
}
