// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package core implements the Dante workflow execution engine.
// It manages workflow execution, task orchestration, and result reporting.
package core

import (
	"context"
	stderrors "errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jedib0t/go-pretty/table"
	"github.com/nvidia/dante/src/dante/pkg/clock"
	"github.com/nvidia/dante/src/dante/pkg/errors"
	"github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_generator"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	tasklifecycle "github.com/nvidia/dante/src/dante/pkg/task_lifecycle"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/tasks"
)

type taskCommand struct {
	invocation tasks.TaskInvocation
	initFunc   initFunc
}

type runnableTask struct {
	invocation tasks.TaskInvocation
	task       tasks.Task
}

func Execute(workflow string, conf tasks.WorkflowConfig) error {
	secrets.Collect(conf)
	if workflow == "" {
		conf, workflow = injectWorkflow(conf, conf.Workflow)
	}
	if workflow == "deploy" {
		conf = injectDeployForBackwardsCompatibility(conf)
	}
	if workflow == "destroy" {
		conf = injectDestroyForBackwardsCompatibility(conf)
	}

	conf.WorkflowName = workflow

	_, err := doWorkflow(workflow, conf)
	if err != nil {
		log.Error(fmt.Sprintf("failed to execute workflow: %s", err))
	} else {
		log.Info("Workflow completed successfully.")
	}

	shouldBlock := conf.Global.BlockOnExit != "never" && (conf.Global.BlockOnExit == "always" || *conf.Global.Visualizer.Enabled || *conf.Global.Streamer.Enabled)
	if shouldBlock {
		select {}
	}
	return err
}

func doWorkflow(workflow string, conf tasks.WorkflowConfig) (results tasks.WorkflowResults, err error) {
	exec.ConfigureExec(conf)
	err = setupWorkflowEngine(conf)
	if err != nil {
		return results, fmt.Errorf("failed to setup workflow engine: %w", err)
	}

	c, r := startWorkflowEngine(conf)
	c <- WorkflowEngineCommand{
		Tag:            CommandTagRunWorkflow,
		WorkflowConfig: conf,
		Workflow:       workflow,
	}
	res := <-r

	err = teardownWorkflowEngine(conf, res.Results)
	if err != nil {
		log.Error(fmt.Sprintf("Failed to teardown workflow engine: %s", err))
	}

	return res.Results, res.Err
}

func startWorkflowEngine(c tasks.WorkflowConfig) (chan<- WorkflowEngineCommand, <-chan WorkflowEngineResults) {
	ctx, cls := context.WithCancel(context.Background())
	pipes := startWatchdog(ctx)
	currentReportDir := c.Global.Reporter.File.Directory
	currentReportDirMu := sync.RWMutex{}
	setCurrentReportDir := func(path string) {
		currentReportDirMu.Lock()
		defer currentReportDirMu.Unlock()
		currentReportDir = path
	}
	getCurrentReportDir := func() string {
		currentReportDirMu.RLock()
		defer currentReportDirMu.RUnlock()
		return currentReportDir
	}

	if *c.Global.Visualizer.Enabled {
		svr, err := report_visualizer.NewServer(report_visualizer.Config{
			UseLiveReport:            c.Global.Visualizer.ReportFile == "",
			WorkspaceDir:             c.Global.WorkspaceDir,
			CurrentReportDirProvider: getCurrentReportDir,
			ReportFile:               c.Global.Visualizer.ReportFile,
			// StatsFile is only meaningful for static/offline report viewing.
			// Passing it through here lets the visualizer pair an archived
			// report.json with its archived stats.json without changing live
			// workflow stats collection.
			StatsFile: c.Global.Visualizer.StatsFile,
			Port:      c.Global.Visualizer.Port,
			Host:      c.Global.Visualizer.Host,
			Theme:     c.Global.Visualizer.Theme,

			OpenClawProxy:   c.Global.Visualizer.OpenClawProxy,
			HermesProxy:     c.Global.Visualizer.HermesProxy,
			OpenAPIProxy:    c.Global.Visualizer.OpenAPIProxy,
			NICoUI:          c.Global.Visualizer.NICoUI,
			ManagedVMs:      c.Global.Visualizer.ManagedVMs,
			NICoK8sProxy:    c.Global.Visualizer.NICoK8sProxy,
			NICoRESTProxy:   c.Global.Visualizer.NICoRESTProxy,
			TemporalProxy:   c.Global.Visualizer.TemporalProxy,
			KeycloakProxy:   c.Global.Visualizer.KeycloakProxy,
			StratumSIMProxy: c.Global.Visualizer.StratumSIMProxy,

			AllowedRetryTasks: configuredRetryTasks(c),
			RunTasksCallback: func(ss []string) {
				pipes.commandsIn <- WorkflowEngineCommand{
					Tag:   CommandTagReRunWithTasks,
					Tasks: ss,
				}
			},

			DantAI: report_visualizer.DantAIConfig{
				Enabled:      c.Global.Visualizer.MCP.Enabled != nil && *c.Global.Visualizer.MCP.Enabled,
				ClientConfig: clientConfigPtr(c.Clients()),
			},
		})
		if err != nil {
			log.Fatal(err)
		}
		go svr.Listen()
	}
	if *c.Global.Streamer.Enabled {
		svr, err := streamer.NewServer(streamer.Config{
			Port: c.Global.Streamer.Port,
			Host: c.Global.Streamer.Host,
		})
		if err != nil {
			log.Fatal(err)
		}
		go svr.Listen()
		log.Info(fmt.Sprintf("Listening on %s", getStreamerLink(c)))
	}

	go func() {
		defer cls()

		lastRunWorkflow := c
		workflow := ""
		for command := range pipes.commandsOut {
			var err error
			var result tasks.WorkflowResults
			switch command.Tag {
			case CommandTagReRunWithTasks:
				lastRunWorkflow, workflow = injectWorkflow(lastRunWorkflow, command.Tasks)
				command.WorkflowConfig = lastRunWorkflow
				command.Workflow = workflow
				fallthrough
			case CommandTagRunWorkflow:
				lastRunWorkflow = command.WorkflowConfig
				result, err = runWorkflow(command.Workflow, lastRunWorkflow, func(resolved tasks.WorkflowConfig) {
					setCurrentReportDir(resolved.Global.Reporter.File.Directory)
				})
			default:
				err = fmt.Errorf("command tag not understood: %s", command.Tag)
			}
			pipes.resultsIn <- WorkflowEngineResults{Err: err, Results: result}
		}
	}()

	return pipes.commandsIn, pipes.resultsOut
}

func runWorkflow(workflow string, c tasks.WorkflowConfig, reportPathsResolved func(tasks.WorkflowConfig)) (results tasks.WorkflowResults, err error) {
	// Defer stats shutdown to ensure all telemetry is flushed
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stats.Shutdown(shutdownCtx); err != nil {
			log.Warn(fmt.Sprintf("Failed to shutdown stats provider: %v", err))
		}
	}()

	c, err = c.ResolveReportPaths(clock.Now().UTC())
	if err != nil {
		return results, fmt.Errorf("failed to resolve report directories: %w", err)
	}
	if reportPathsResolved != nil {
		reportPathsResolved(c)
	}
	results, tasksError := executeTasks(workflow, c)
	if tasksError != nil {
		log.Error(tasksError.Error())
	}
	results, reportError := report_generator.GenerateReport(c, results)
	if reportError != nil {
		log.Error(reportError.Error())
	}

	return results, stderrors.Join(tasksError, reportError)
}

func executeTasks(workflow string, c tasks.WorkflowConfig) (r tasks.WorkflowResults, err error) {
	todo, ok := c.Workflows[workflow]
	if !ok {
		return r, fmt.Errorf("workflow not found in config: %s", workflow)
	}

	initFuncs := make([]taskCommand, 0, len(todo))
	for _, t := range todo {
		f, ok := initFuncNames[t.Name]
		if !ok {
			return r, fmt.Errorf("task not understood: %s", t.Name)
		}
		initFuncs = append(initFuncs, taskCommand{invocation: t, initFunc: f})
	}

	secrets.Collect(c)
	log.InitLogging(c.Global.Logging)
	log.BeginWorkflow()
	registerWorkflowGlobalLinks(c)
	tasklifecycle.BeginWorkflow()
	for _, t := range todo {
		// Make the workflow shape visible to the report visualizer before task
		// initialization starts. Some task init paths can take long enough that
		// waiting for the first task log leaves the UI temporarily empty.
		log.RegisterTask(t.Name)
	}

	ValidateSettings(c)

	tasksList := []runnableTask{}
	for _, f := range initFuncs {
		log.Info(fmt.Sprintf("Initing task %s", f.invocation.Name))
		stepConfig, err := c.WithTaskInvocationConfig(f.invocation)
		if err != nil {
			return r, err
		}
		s, err := f.initFunc(stepConfig)
		if err != nil {
			return r, fmt.Errorf("failed to init task: %w", err)
		}
		tasksList = append(tasksList, runnableTask{invocation: f.invocation, task: s})
	}
	sugs := log.LoadSuggestions()
	if len(sugs) > 0 {
		err = printSuggestions(sugs)
		if err != nil {
			return r, err
		}
		if *c.Global.ExitOnSuggestion {
			return r, errors.ErrInvalidConfig
		}
		log.Warn("Config suggestions found, but continuing because global.exit_on_suggestion=false")
	}

	cursorState, err := prepareWorkflowCursor(c, workflow, todo)
	if err != nil {
		return r, err
	}
	r, err = cursorState.restore()
	if err != nil {
		return r, fmt.Errorf("failed to restore workflow boundary: %w", err)
	}
	// Checkpoint restoration replaces the complete action-log prefix. Re-register
	// configured process-level entry points so older checkpoints and checkpoints
	// written before server startup cannot remove them from Visualizer navigation.
	registerWorkflowGlobalLinks(c)
	for _, invocation := range todo {
		log.RegisterTask(invocation.Name)
	}
	resumeStartIndex := cursorState.resumeStartIndex()
	if c.Resume && cursorState.restored != nil {
		if err := restoreResumedNICoUI(c, r); err != nil {
			return r, fmt.Errorf("restore NICo UI connections after workflow resume: %w", err)
		}
	}
	if c.Resume {
		log.Notice(fmt.Sprintf("Resume enabled; using report directory %s", c.ReportDir))
		if cursorState.enabled {
			if resumeStartIndex >= len(tasksList) {
				log.Notice("Workflow cursor indicates all tasks have already completed")
			} else {
				log.Notice(fmt.Sprintf("Workflow cursor will resume at task %d (%s)", resumeStartIndex, tasksList[resumeStartIndex].task.GetName()))
			}
		}
	}

	// Create base context with workflow information for telemetry
	baseCtx := stats.ContextWithWorkflowInfo(
		context.Background(),
		workflow,
		"", // Task name will be added per-task
		string(c.Global.Environment),
	)
	_ = baseCtx // Will be used when tasks accept context

	var killingError error
	recordCheckpointFailure := func(index int, taskName string, checkpointErr error) {
		log.Error(fmt.Sprintf("Failed to persist workflow checkpoint after task %s: %s", taskName, checkpointErr))
		if killingError != nil {
			return
		}
		killingError = fmt.Errorf("failed to persist workflow checkpoint after task %s: %w", taskName, checkpointErr)
		if cursorErr := cursorState.recordFailure(index, taskName, killingError, todo); cursorErr != nil {
			log.Warn(fmt.Sprintf("Failed to update workflow cursor after checkpoint failure: %s", cursorErr))
		}
	}
	taskOccurrences := make(map[string]int)
	for index, runnable := range tasksList {
		t := runnable.task
		name := t.GetName()
		taskOccurrences[name]++
		lifecycleState := taskInvocationState(c.WorkflowName, name, index+1, taskOccurrences[name])
		log.SetTaskContext(name, 0)
		if c.Resume && index < resumeStartIndex {
			// The checkpoint already contains the exact action-log and lifecycle
			// prefix. Do not synthesize another completion or skip event here.
			log.SetTaskContext("", 0)
			log.Info(fmt.Sprintf("Restored task %s from workflow checkpoint", name))
			continue
		}
		log.Notice(fmt.Sprintf("Running task %s", name))

		controlConfig := c.GetTaskControlConfig(name)
		if controlConfig.Skip {
			log.Notice(fmt.Sprintf("Skipping task %s", name))
			// Publish skip state from the workflow engine, not from tasks,
			// because skipped tasks never enter Task.Run. This keeps lifecycle
			// telemetry complete without making task implementations aware of
			// skip/run_when policy.
			publishTaskSkip(lifecycleState, name, "task control skip")
			if killingError == nil {
				if err := cursorState.recordExpectedSkip(index, name, "task control skip", todo, r); err != nil {
					recordCheckpointFailure(index, name, err)
				}
			}
			continue
		}
		switch controlConfig.RunWhen {
		case tasks.RunWhenNever:
			log.Debug(fmt.Sprintf("Skipping task %s because task is set to never run", name))
			publishTaskSkip(lifecycleState, name, "run_when=never")
			if killingError == nil {
				if err := cursorState.recordExpectedSkip(index, name, "run_when=never", todo, r); err != nil {
					recordCheckpointFailure(index, name, err)
				}
			}
			continue
		case tasks.RunWhenAlways:
			// Pass
		case tasks.RunWhenUnhealthy:
			if killingError == nil {
				log.Debug(fmt.Sprintf("Skipping task %s because workflow is healthy", name))
				publishTaskSkip(lifecycleState, name, "workflow is healthy and run_when=unhealthy")
				if err := cursorState.recordExpectedSkip(index, name, "workflow is healthy and run_when=unhealthy", todo, r); err != nil {
					recordCheckpointFailure(index, name, err)
				}
				continue
			}
		case tasks.RunWhenHealthy:
			fallthrough
		default:
			if killingError != nil {
				log.Debug(fmt.Sprintf("Skipping task %s because workflow is unhealthy", name))
				publishTaskSkip(lifecycleState, name, "workflow is unhealthy")
				continue
			}
		}

		var taskRunDuration time.Duration
		r, taskRunDuration, err = runTask(t, r, controlConfig, lifecycleState)
		if err != nil {
			log.Error(fmt.Sprintf("Task %s failed to complete", t.GetName()))
			log.Error(err.Error())
			if killingError == nil {
				killingError = err
				if cursorErr := cursorState.recordFailure(index, name, err, todo); cursorErr != nil {
					log.Warn(fmt.Sprintf("Failed to update workflow cursor after task %s failed: %s", name, cursorErr))
				}
			}
		} else {
			log.Notice(fmt.Sprintf("Task %s completed successfully in %s", t.GetName(), taskRunDuration))
			if killingError == nil {
				// Set global attributes before checkpointing so later resumed tasks
				// receive the same metric labels as an uninterrupted workflow.
				if attrProvider, ok := t.(tasks.AttributeProvider); ok {
					attrs := attrProvider.GetAttributes(r)
					for key, value := range attrs {
						stats.SetGlobalAttribute(key, value)
					}
				}
				if err := cursorState.recordSuccess(index, name, todo, r); err != nil {
					recordCheckpointFailure(index, name, err)
				}
			}
		}

	}

	log.SetTaskContext("", 0)
	if killingError == nil {
		if err := cursorState.recordCompleted(todo); err != nil {
			log.Warn(fmt.Sprintf("Failed to update workflow cursor after workflow completed: %s", err))
		}
	}
	return r, killingError
}

func registerWorkflowGlobalLinks(c tasks.WorkflowConfig) {
	if c.Global.Visualizer.Enabled == nil || !*c.Global.Visualizer.Enabled {
		return
	}
	nicoUI := report_visualizer.NormalizeNICoUIConfig(c.Global.Visualizer.NICoUI)
	if nicoUI.Enabled == nil || !*nicoUI.Enabled {
		return
	}
	log.LogGlobalLink(log.Link{
		Name:        "NICo UI",
		URL:         report_visualizer.NICoUIURL(c),
		Description: "Incubating NICo operations UI backed by NICo APIs",
	})
}

func runTask(t tasks.Task, r tasks.WorkflowResults, controlConfig tasks.TaskControlConfig, lifecycleBase tasklifecycle.State) (outResults tasks.WorkflowResults, duration time.Duration, err error) {
	name := t.GetName()

	ctx, cls := context.WithCancel(context.Background())
	defer cls()

	successes := 0
	failures := 0
	attempt := 0
	var lastAttemptStartedAt time.Time
	var lastAttemptDuration time.Duration

	sc := stats.NewCounter(fmt.Sprintf("%s_successes", name),
		stats.WithDescription(fmt.Sprintf("Successes for task %s", name)))
	ac := stats.NewCounter(fmt.Sprintf("%s_attempts", name),
		stats.WithDescription(fmt.Sprintf("Task attempts for task %s", name)))
	rc := stats.NewCounter(fmt.Sprintf("%s_result", name),
		stats.WithDescription(fmt.Sprintf("Classified result for task %s", name)))

	for {
		attempt += 1
		log.SetTaskContext(name, attempt)
		attemptStartedAt := time.Now()
		// Task lifecycle publication is a shared side channel for stats and
		// reports. It deliberately sits outside Task.Run so every task gets the
		// same attempt/start/final-state semantics and so publisher failures do
		// not become task failures.
		runningState := lifecycleBase
		runningState.State = "running"
		runningState.Attempt = attempt
		runningState.StartedAt = attemptStartedAt
		tasklifecycle.Publish(name, runningState)

		r, err = t.Run(r)
		attemptDuration := time.Since(attemptStartedAt)
		lastAttemptStartedAt = attemptStartedAt
		lastAttemptDuration = attemptDuration
		duration = attemptDuration
		if err != nil {
			// Print a concise reason before the generic task failure wrapper.
			// Command packages that own stdout/stderr may already have emitted
			// this; log.ErrorReason dedupes per task attempt so core remains a
			// fallback for tasks that do not use those shared wrappers.
			log.ErrorReason(err)
			log.Notice(fmt.Sprintf("Task %s failed: %s", name, err))
			log.Error(fmt.Sprintf("Task %s failed: %s", name, err))
			failures += 1
			result, innerErr := classifyTaskError(err)
			rc.Record(ctx, 1,
				stats.Attribute{Key: "task", Value: name},
				stats.Attribute{Key: "result", Value: result},
				stats.Attribute{Key: "error", Value: innerErr})
			failedState := runningState
			failedState.State = "failed"
			failedState.Duration = attemptDuration
			failedState.Error = err.Error()
			tasklifecycle.Publish(name, failedState)
		} else {
			sc.Record(ctx, 1, stats.Attribute{Key: "task", Value: name})
			successes += 1
			rc.Record(ctx, 1,
				stats.Attribute{Key: "task", Value: name},
				stats.Attribute{Key: "result", Value: "success"},
				stats.Attribute{Key: "error", Value: ""})
			successState := runningState
			successState.State = "success"
			successState.Status = "success"
			successState.Duration = attemptDuration
			tasklifecycle.Publish(name, successState)
		}
		ac.Record(ctx, 1, stats.Attribute{Key: "task", Value: name})

		if controlConfig.NumExecutions > 0 && attempt >= controlConfig.NumExecutions {
			break
		} else if controlConfig.NumExecutions == 0 {
			if controlConfig.MinSuccesses > 0 && successes >= controlConfig.MinSuccesses {
				break
			}

			// Check if we've reached max retries
			if controlConfig.MaxRetries > 0 && failures >= controlConfig.MaxRetries {
				// Emit the final abort state as a separate lifecycle update. The
				// earlier per-attempt failure records the task's own error; this
				// update records that core retry policy is what stopped the
				// workflow.
				abortState := runningState
				abortState.State = "failed"
				abortState.Status = "failed"
				abortState.Duration = attemptDuration
				abortState.Error = err.Error()
				tasklifecycle.Publish(name, abortState)
				return r, duration, fmt.Errorf("failed to execute task %s - aborting", name)
			}
		}

		time.Sleep(controlConfig.RetryDelay)
	}
	if successes < controlConfig.MinSuccesses {
		// MinSuccesses can fail even when the last attempt succeeded. Keep this
		// lifecycle event in core so reports reflect the workflow-control
		// failure rather than incorrectly blaming a task implementation.
		minSuccessState := lifecycleBase
		minSuccessState.State = "failed"
		minSuccessState.Status = "failed"
		minSuccessState.Attempt = attempt
		minSuccessState.StartedAt = lastAttemptStartedAt
		minSuccessState.Duration = lastAttemptDuration
		minSuccessState.Error = fmt.Sprintf("task %s didn't hit min successes after all attempts - aborting", name)
		tasklifecycle.Publish(name, minSuccessState)
		return r, duration, fmt.Errorf("task %s didn't hit min successes after all attempts - aborting", name)
	}
	return r, duration, nil
}

// classifyTaskError extracts two values from a task error for the {task}_result metric:
//   - result: the sentinel error category (low-cardinality, stable label for grouping)
//   - error:  the innermost error message (the actual reason from the streamer/proxy)
//
// Result categories map directly to sentinel error names without abstraction:
//   - "connection_failed":  stream connection could not be established
//   - "first_frame_failed": first frame capture failed after connection
//   - "macro_failed":       command macro execution failed (timeout, Kit unresponsive, ERROR status)
//   - "config_invalid":     configuration error prevented the task from starting
//   - "unknown":            unexpected error (catch-all)
//
// The error label contains the innermost unwrapped error message, which is the
// actual signal from the streamer/proxy (e.g., "stream disconnected unexpectedly
// during connection"). This enables grouping by exact failure reason in Grafana.
//
// See OMPE-93633 for the SLO result classification design.
func classifyTaskError(err error) (result string, innerError string) {
	if err == nil {
		return "success", ""
	}

	// Classify based on sentinel error messages.
	// We match on sentinel messages rather than importing task packages
	// to avoid circular dependency between core and tasks/performance_test.
	msg := err.Error()
	switch {
	case strings.Contains(msg, "connection failed"):
		result = "connection_failed"
	case strings.Contains(msg, "first frame capture failed"):
		result = "first_frame_failed"
	case strings.Contains(msg, "command macro failed"):
		result = "macro_failed"
	case strings.Contains(msg, "invalid task configuration"),
		strings.Contains(msg, "invalid config"):
		result = "config_invalid"
	default:
		result = "unknown"
	}

	// Extract the innermost error message — the real signal.
	innerError = innermostError(err)

	return result, innerError
}

// innermostError unwraps an error chain and returns the deepest error message.
// This strips the sentinel and wrapper context, leaving the actual failure
// reason from the streamer, proxy, or browser (e.g., "stream disconnected
// unexpectedly during connection").
func innermostError(err error) string {
	inner := err
	for {
		unwrapped := stderrors.Unwrap(inner)
		if unwrapped == nil {
			break
		}
		inner = unwrapped
	}
	return inner.Error()
}

func taskInvocationState(workflowName, taskName string, invocationIndex, occurrence int) tasklifecycle.State {
	return tasklifecycle.State{
		WorkflowName:    workflowName,
		InvocationIndex: invocationIndex,
		Occurrence:      occurrence,
		InvocationID:    fmt.Sprintf("%s:%d:%d:%s", workflowName, invocationIndex, occurrence, taskName),
	}
}

func publishTaskSkip(state tasklifecycle.State, taskName, reason string) {
	// Skip publication is intentionally best-effort and one-way. The lifecycle
	// package has no return value by design so report/metrics subscribers cannot
	// perturb workflow execution.
	state.State = "skipped"
	state.Status = "skipped"
	state.Reason = reason
	tasklifecycle.Publish(taskName, state)
}

func printSuggestions(sugs []log.TaskSuggestion) error {
	envs := make([]string, 0)
	tw := table.NewWriter()
	tw.AppendHeader(table.Row{"#", "Message", "Help Text", "Env Vars", "Yaml"})
	for i, s := range sugs {
		snip, err := s.Config.GenerateExampleSnippet(s.Field, s.Example)
		if err != nil {
			return err
		}
		envs = append(envs, fmt.Sprintf("%s=%s", snip.EnvVars[0], s.Example))
		tw.AppendRow(table.Row{
			i,
			utils.WrapLine(s.Msg),
			utils.WrapLine(snip.HelpText),
			strings.Join(snip.EnvVars, "\n"),
			snip.YAML,
		})
	}
	fmt.Println(tw.Render())

	fmt.Print("Or - add these values to your .env file: \n\n")
	fmt.Println(strings.Join(envs, "\n"))
	fmt.Print("\n\n")
	return nil
}

func setupWorkflowEngine(conf tasks.WorkflowConfig) error {
	// Set global telemetry labels (applied to all metrics)
	for key, value := range conf.Global.Telemetry.Labels {
		stats.SetGlobalAttribute(key, value)
	}

	// Initialize stats provider with OTLP configuration if enabled
	if conf.Global.OTLPCollector.Metrics.Enabled || conf.Global.OTLPCollector.Traces.Enabled {
		otlpConfig, err := stats.ConvertTasksConfigToOTLPConfig(stats.TasksOTLPCollectorConfig{
			Metrics: stats.TasksOTLPExporterConfig{
				Enabled:     conf.Global.OTLPCollector.Metrics.Enabled,
				Endpoint:    conf.Global.OTLPCollector.Metrics.Endpoint,
				Protocol:    conf.Global.OTLPCollector.Metrics.Protocol,
				Headers:     conf.Global.OTLPCollector.Metrics.Headers,
				Timeout:     conf.Global.OTLPCollector.Metrics.Timeout,
				Insecure:    conf.Global.OTLPCollector.Metrics.Insecure,
				Compression: conf.Global.OTLPCollector.Metrics.Compression,
			},
			Traces: stats.TasksOTLPExporterConfig{
				Enabled:     conf.Global.OTLPCollector.Traces.Enabled,
				Endpoint:    conf.Global.OTLPCollector.Traces.Endpoint,
				Protocol:    conf.Global.OTLPCollector.Traces.Protocol,
				Headers:     conf.Global.OTLPCollector.Traces.Headers,
				Timeout:     conf.Global.OTLPCollector.Traces.Timeout,
				Insecure:    conf.Global.OTLPCollector.Traces.Insecure,
				Compression: conf.Global.OTLPCollector.Traces.Compression,
			},
		})
		if err != nil {
			return fmt.Errorf("failed to convert OTLP config: %w", err)
		} else {
			stats.InitProviderWithOTLPConfig(otlpConfig)
			log.Info("OTLP stats provider initialized")
		}
	}

	err := validateClients(conf)
	if err != nil {
		return fmt.Errorf("some required client failed to init: %w", err)
	}
	return nil
}

func teardownWorkflowEngine(conf tasks.WorkflowConfig, results tasks.WorkflowResults) error {
	if *conf.Global.Visualizer.Enabled {
		link := getVisualizerLink(conf)
		log.Info(fmt.Sprintf("Serving the report visualizer web client at %s", link))
		log.LogGlobalLink(log.Link{
			Name:        "Visualizer",
			URL:         link,
			Description: "The dante visualizer - if you're see this, you don't need this link.",
		})
	}
	if *conf.Global.Streamer.Enabled {
		link := getStreamerLink(conf)
		log.Info(fmt.Sprintf("Serving the debug kit streaming web client at %s", link))
		log.LogGlobalLink(log.Link{
			Name:        "Streamer",
			URL:         link,
			Description: "The dante kit web client. Useful for validating a stream with your eyeballs.",
		})
	}
	if conf.WorkflowName == "deploy" {
		log.Info("deploy finished, to clean up resources created by deploy, run 'dante destroy'.")
	}
	return nil
}

func getStreamerLink(conf tasks.WorkflowConfig) string {
	return streamer.GetLink(conf, streamer.GetLinkRequest{
		MaxReconnects: 60,
	})
}

func getVisualizerLink(conf tasks.WorkflowConfig) string {
	return fmt.Sprintf("http://%s:%d", conf.Global.Visualizer.Host, conf.Global.Visualizer.Port)
}

func injectWorkflow(w tasks.WorkflowConfig, taskNames []string) (tasks.WorkflowConfig, string) {
	key := uuid.NewString()
	l := make([]tasks.TaskInvocation, 0, len(taskNames))
	for _, t := range taskNames {
		l = append(l, tasks.TaskInvocation{
			Name: t,
		})
	}
	w.Workflows[key] = l
	return w, key
}

// clientConfigPtr converts ClientConfig value to pointer
func clientConfigPtr(config tasks.ClientConfig) *tasks.ClientConfig {
	return &config
}

// configuredRetryTasks limits browser reruns to tasks present in trusted workflow configuration.
func configuredRetryTasks(c tasks.WorkflowConfig) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, task := range c.Workflows[c.WorkflowName] {
		if !seen[task.Name] {
			seen[task.Name] = true
			out = append(out, task.Name)
		}
	}
	return out
}
