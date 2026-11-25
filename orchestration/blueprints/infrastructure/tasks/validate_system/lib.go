// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_system

import (
	"fmt"
	"regexp"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_system/types"
)

const (
	StrategyExec      = "exec"
	StrategyNodeLabel = "node_labels"
	TaskName          = "validate-system"
	Description       = "Validate system configuration and drivers"
)

type Task struct {
	config       types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {

	t := Task{
		workflowConf: conf,
		config:       conf.Tasks.ValidateSystem,
	}
	switch conf.Global.Environment {
	case tasks.EnvironmentAKS:
	case tasks.EnvironmentEKS, tasks.EnvironmentNVCFBYOC:
	case tasks.EnvironmentMicrok8s:
	case tasks.EnvironmentGenericK8s:
	case tasks.EnvironmentNVCF:
		t.config.Skip = true
		log.Notice("ValidateSystem not implemented for environment - no access to host", "env", conf.Global.Environment)
	default:
		t.config.Skip = true
		log.Notice("ValidateSystem not implemented for environment", "env", conf.Global.Environment)
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.config.Skip {
		log.Notice("OK: ValidateSystem skipped")
		return r, nil
	}
	r.ValidateSystem = &types.Result{}

	// Start timer for 5 minutes with 15-second retry intervals
	timeout := 5 * time.Minute
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	deadline := time.Now().Add(timeout)

	for time.Now().Before(deadline) {
		var err error
		success := true

		// Try all strategies
		for _, s := range t.workflowConf.Tasks.ValidateSystem.Strategies {
			switch s {
			case StrategyExec:
				r, err = t.checkExec(r)
				if err != nil {
					log.Warn("checkExec failed, will retry", "err", err.Error())
					success = false
				}
			case StrategyNodeLabel:
				r, err = t.checkNodeLabelsByNodeTypeLabel(r)
				if err != nil {
					log.Warn("checkNodeLabelsByNodeTypeLabel failed, will retry", "err", err.Error())
					success = false
				}
			default:
				log.Warn("Invalid strategy passed", "strat", s)
				continue
			}
		}

		// If all strategies succeeded, return success
		if success {
			log.Notice("Validation completed successfully")
			return r, nil
		}

		// Wait for next ticker or timeout
		select {
		case <-ticker.C:
			remaining := time.Until(deadline)
			log.Notice("Retrying validation in 15 seconds...", "remaining_time", remaining.String())
			continue
		case <-time.After(time.Until(deadline)):
			log.Error("Validation timeout reached after 5 minutes")
			return r, fmt.Errorf("validation timeout: failed after 5 minutes of retries")
		}
	}

	return r, fmt.Errorf("validation timeout: failed after 5 minutes of retries")
}

func (t Task) checkDriverVersion(driver string) {
	validDriver := false
	for _, d := range t.config.AllowedDriverVersions {
		re, err := regexp.Compile(d)
		if err != nil {
			log.Error("Invalid driver version passed - must be valid regex", "err", err.Error())
			continue
		}
		if re.MatchString(driver) {
			validDriver = true
			break
		}
	}
	if !validDriver {
		log.Error("Driver version does not match any expected versions", "has", driver, "allowed", t.config.AllowedDriverVersions)
	}
}

func (t Task) GetName() string {
	return TaskName
}
