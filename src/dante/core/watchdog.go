// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"context"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
)

type enginePipes struct {
	commandsIn  chan<- WorkflowEngineCommand
	commandsOut <-chan WorkflowEngineCommand

	resultsIn  chan<- WorkflowEngineResults
	resultsOut <-chan WorkflowEngineResults
}

func startWatchdog(ctx context.Context) enginePipes {
	inc := make(chan WorkflowEngineCommand, 1000)
	inr := make(chan WorkflowEngineResults, 1000)

	outc := make(chan WorkflowEngineCommand, 1000)
	outr := make(chan WorkflowEngineResults, 1000)

	go func() {
		t := time.NewTicker(100 * time.Millisecond)
		activeIndex := 0

		executedWorkflows := make([]report_visualizer.WorkflowExecution, 0)
		totalSubmitted := 0
		totalFinished := 0
		totalErrors := 0
		for {
			select {
			case c := <-inc:
				// Track stats about passed commands by adding ourselves in between the in/out channels
				totalSubmitted += 1
				exec := report_visualizer.WorkflowExecution{}
				switch c.Tag {
				case CommandTagRunWorkflow:
					exec.Tasks = workflowTaskNames(c.WorkflowConfig, c.Workflow)
				case CommandTagReRunWithTasks:
					exec.Tasks = c.Tasks
				default:
					// pass
				}
				executedWorkflows = append(executedWorkflows, exec)
				outc <- c
			case r := <-inr:
				// Same, but with results
				totalFinished += 1
				if r.Err != nil {
					totalErrors += 1
				}

				executedWorkflows[activeIndex].Complete = true
				executedWorkflows[activeIndex].Result = r.Err
				activeIndex += 1

				outr <- r
			case <-ctx.Done():
				return
			case <-t.C:
			}

			lastAction := log.GetTimeOfLastAction()
			currentlyRunning := totalSubmitted > totalFinished
			stuck := lastAction.Before(time.Now().Add(-1 * 15 * time.Minute))
			status := report_visualizer.EngineStatusUnknown
			switch {
			case currentlyRunning:
				status = report_visualizer.EngineStatusRunning
			case stuck:
				status = report_visualizer.EngineStatusStuck
			default:
				status = report_visualizer.EngineStatusIdle
			}

			report_visualizer.UpdateEngineStats(report_visualizer.EngineStats{
				ExecutedWorkflows: executedWorkflows,

				TotalWorkflowsSubmitted: totalSubmitted,

				TotalWorkflowsFinished: totalFinished,
				TotalWorkflowsErrored:  totalErrors,

				LastAction: lastAction,
				Status:     status,
			})
		}

	}()
	return enginePipes{
		commandsIn:  inc,
		commandsOut: outc,

		resultsIn:  inr,
		resultsOut: outr,
	}
}

func workflowTaskNames(conf tasks.WorkflowConfig, workflow string) []string {
	if workflow != "" {
		if invocations, ok := conf.Workflows[workflow]; ok {
			taskNames := make([]string, 0, len(invocations))
			for _, invocation := range invocations {
				taskNames = append(taskNames, invocation.Name)
			}
			return taskNames
		}
	}
	return append([]string(nil), conf.Workflow...)
}
