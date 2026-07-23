// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dummy

import (
	"os"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dummy/types"
)

const (
	TaskName    = "dummy"
	Description = "No-op task for testing and validation"
)

type Task struct {
	Config types.Config
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	log.Info("Initializing dummy state")
	return Task{
		Config: conf.Tasks.Dummy,
	}, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	// Start timing the task execution
	ctx := stats.StartTrace("dummy_task_execution",
		stats.WithDescription("Duration of dummy task execution"),
		stats.WithTraceUnit("ns"))

	// Create a counter to track task executions
	counter := stats.NewCounter("dummy_task_executions",
		stats.WithDescription("Number of dummy task executions"))

	// Record the execution with attributes
	counter.Record(ctx, 1,
		stats.Attribute{Key: "task_name", Value: t.GetName()},
		stats.Attribute{Key: "success", Value: true})

	// Log the task execution
	log.Info("Running dummy state")

	// If output file is configured, write a simple report
	if t.Config.OutputFile != "" {
		log.Info("Writing dummy output", "file", t.Config.OutputFile)
		// Create parent directory if it doesn't exist
		dir := filepath.Dir(t.Config.OutputFile)
		if err := os.MkdirAll(dir, 0755); err != nil {
			log.Warn("Failed to create output directory", "error", err, "dir", dir)
		}
		content := "Dummy task executed successfully at " + time.Now().Format(tasks.StandardTimeFormat) + "\n"
		if err := os.WriteFile(t.Config.OutputFile, []byte(content), 0644); err != nil {
			log.Warn("Failed to write output file", "error", err)
		}
	}

	// Sleep for a short time to make the trace duration more noticeable
	time.Sleep(10 * time.Millisecond)

	// Stop the trace and record the duration
	stats.StopTrace(ctx, stats.Attribute{Key: "success", Value: true})

	return r, nil
}

func (t Task) GetName() string {
	return TaskName

}
