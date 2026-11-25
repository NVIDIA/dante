// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package sleep

import (
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/sleep/types"
)

const (
	TaskName    = "sleep"
	Description = "Pauses workflow execution for a specified duration"
)

type Task struct {
	conf types.Config
}

func InitTask(c tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		conf: c.Tasks.Sleep,
	}
	return &t, nil
}

func (t *Task) GetName() string {
	return TaskName
}

func (t *Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: Sleep task skipped")
		return r, nil
	}

	if t.conf.Duration <= 0 {
		log.Warn("Sleep duration is zero or negative, skipping sleep")
		return r, nil
	}

	log.Notice("Sleeping for " + t.conf.Duration.String())
	time.Sleep(t.conf.Duration)
	log.Notice("OK: Sleep completed")

	return r, nil
}
