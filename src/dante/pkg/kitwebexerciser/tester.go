// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
)

// RunTest executes a test specification against a WebRTC stream connection.
// It takes a test spec, an active stream connection, and returns a detailed test report.
// RunTest acquires exclusive access to the connection for the duration of the test.
func RunTest(ctx context.Context, spec TestSpec, conn streamer.Connection) (TestReport, error) {
	// Acquire exclusive lock on the stream connection
	conn.Lock()
	defer conn.Unlock()

	report := TestReport{
		TestName:    spec.TestCase.Name,
		StartTime:   time.Now(),
		Timings:     make(map[string]Timing),
		StepResults: make([]StepResult, 0),
	}

	// Initialize step context for variable substitution
	stepCtx := &stepContext{
		stepResults: make(map[string]interface{}),
		testFileDir: ".", // Default to current directory
		waiters:     make(map[int]*eventWaiter),
	}

	log.Notice("Starting test execution", "test", spec.TestCase.Name)
	log.Info("Test description", "description", spec.TestCase.Description)
	log.Info("Total steps", "count", len(spec.TestCase.Steps))

	// Set up a shared event handler for all test steps
	conn.SetEventHandler(func(eventType string, payload any) {
		handleTestEvent(eventType, payload, stepCtx)
	})

	// Execute all test steps
	stageStart := time.Now()
	for i, step := range spec.TestCase.Steps {
		stepResult := executeStep(ctx, conn, step, i, stepCtx)
		report.StepResults = append(report.StepResults, stepResult)

		if !stepResult.Success {
			report.Success = false
			report.Error = fmt.Sprintf("Step %d (%s) failed: %s", i+1, step.Name, stepResult.Error)
			report.EndTime = time.Now()
			report.Duration = report.EndTime.Sub(report.StartTime)
			report.Timings["execute_steps"] = Timing{
				Start:    stageStart,
				End:      time.Now(),
				Duration: time.Since(stageStart),
			}
			return report, fmt.Errorf("%s", report.Error)
		}

		// Store step result by ID for variable substitution
		if step.ID != "" {
			if step.Action == "sendJson" {
				// For sendJson, store both input and output
				stepCtx.stepResults[step.ID] = map[string]interface{}{
					"input":  step.Payload,
					"output": stepResult.Result,
				}
			} else {
				stepCtx.stepResults[step.ID] = stepResult.Result
			}
		}
	}

	report.Timings["execute_steps"] = Timing{
		Start:    stageStart,
		End:      time.Now(),
		Duration: time.Since(stageStart),
	}

	report.Success = true
	report.EndTime = time.Now()
	report.Duration = report.EndTime.Sub(report.StartTime)

	log.Notice("Test completed successfully", "test", spec.TestCase.Name, "duration", report.Duration)

	return report, nil
}

// executeStep runs a single test step and returns its result.
func executeStep(ctx context.Context, conn streamer.Connection, step TestStep, stepIndex int, stepCtx *stepContext) StepResult {
	result := StepResult{
		StepNumber: stepIndex + 1,
		StepID:     step.ID,
		Name:       step.Name,
		Action:     step.Action,
		Success:    false,
	}

	stepIDStr := ""
	if step.ID != "" {
		stepIDStr = fmt.Sprintf("[ID: %s] ", step.ID)
	}

	log.Info(fmt.Sprintf("Executing step %d", stepIndex+1), "id", stepIDStr, "name", step.Name, "action", step.Action)

	// Start stats trace for this step
	trace := stats.StartTrace(
		fmt.Sprintf("test_step_%d_%s", stepIndex+1, step.Action),
		stats.WithDescription(fmt.Sprintf("Step: %s", step.Name)),
		stats.WithTraceUnit("ms"),
	)
	defer func() {
		stats.StopTrace(trace,
			stats.Attribute{Key: "step_name", Value: step.Name},
			stats.Attribute{Key: "step_action", Value: step.Action},
			stats.Attribute{Key: "success", Value: result.Success},
		)
	}()

	startTime := time.Now()

	// Substitute variables in the step configuration
	processedStep, err := substituteVariablesInStep(step, stepCtx)
	if err != nil {
		result.Error = fmt.Sprintf("Variable substitution failed: %s", err)
		result.Duration = time.Since(startTime)
		log.Error("Step failed", "step", stepIndex+1, "error", result.Error)
		return result
	}

	// Execute the appropriate action
	var stepResult map[string]interface{}
	switch step.Action {
	case "sendJson":
		stepResult, err = executeSendJson(ctx, conn, processedStep)
	case "waitForJson":
		stepResult, err = executeWaitForJson(ctx, conn, processedStep, stepCtx)
	case "sleep":
		stepResult, err = executeSleep(ctx, processedStep)
	case "screenshot":
		stepResult, err = executeScreenshot(ctx, conn, processedStep, stepCtx)
	default:
		err = fmt.Errorf("unknown action type: %s", step.Action)
	}

	result.Duration = time.Since(startTime)

	if err != nil {
		result.Error = err.Error()
		log.Error("Step failed", "step", stepIndex+1, "error", err)
		return result
	}

	result.Success = true
	result.Result = stepResult
	log.Info("Step completed", "step", stepIndex+1, "duration", result.Duration)

	return result
}

// executeSendJson sends a JSON payload over the WebRTC data channel.
func executeSendJson(ctx context.Context, conn streamer.Connection, step TestStep) (map[string]interface{}, error) {
	log.Info("Sending JSON payload")

	if step.Payload == nil {
		return nil, fmt.Errorf("payload is required for sendJson action")
	}

	// Marshal payload to JSON string
	payloadBytes, err := json.Marshal(step.Payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}
	payloadStr := string(payloadBytes)

	// Send via Playwright evaluation
	_, err = conn.EvaluateJS(ctx, fmt.Sprintf(`
		(_) => {
			window.AppStreamer.sendMessage(%s);
		}
	`, payloadStr))

	if err != nil {
		return nil, fmt.Errorf("failed to send JSON: %w", err)
	}

	log.Info("JSON payload sent", "payload", payloadStr)

	return map[string]interface{}{
		"sent": true,
	}, nil
}

// handleTestEvent is the shared event handler for all test steps.
// It dispatches events to all registered waiters.
func handleTestEvent(eventType string, payload any, stepCtx *stepContext) {
	// Convert payload to map
	var payloadMap map[string]interface{}
	switch v := payload.(type) {
	case map[string]interface{}:
		payloadMap = v
	case string:
		// Try to unmarshal JSON string
		if err := json.Unmarshal([]byte(v), &payloadMap); err != nil {
			log.Debug("Failed to unmarshal event payload", "error", err, "payload", v)
			return
		}
	default:
		// Try to marshal and unmarshal to convert
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Debug("Failed to marshal event payload", "error", err)
			return
		}
		if err := json.Unmarshal(payloadBytes, &payloadMap); err != nil {
			log.Debug("Failed to unmarshal event payload", "error", err)
			return
		}
	}

	// Add event_type to payload if it's a custom event
	if eventType != "" && eventType != "stream_start" && eventType != "stream_stop" &&
		eventType != "stream_update" && eventType != "stream_stats" {
		// Only set event_type if not already present
		if _, exists := payloadMap["event_type"]; !exists {
			payloadMap["event_type"] = eventType
		}
	}

	// Log every event received during test execution
	log.Info("Test event received", "event_type", eventType, "payload", payloadMap)

	// Check against all active waiters
	stepCtx.waitersMutex.RLock()
	defer stepCtx.waitersMutex.RUnlock()

	matched := false
	for _, waiter := range stepCtx.waiters {
		if validateResponse(payloadMap, waiter.rules) {
			matched = true
			select {
			case waiter.channel <- payloadMap:
				log.Info("Event matched waiter rules", "event_type", eventType)
			default:
				log.Debug("Waiter channel full, dropping event")
			}
		}
	}

	if !matched && len(stepCtx.waiters) > 0 {
		log.Debug("Event did not match any active waiters", "event_type", eventType, "active_waiters", len(stepCtx.waiters))
	}
}

// executeWaitForJson waits for a JSON response that matches validation rules.
// Uses the shared event handler with a waiter registry.
func executeWaitForJson(ctx context.Context, conn streamer.Connection, step TestStep, stepCtx *stepContext) (map[string]interface{}, error) {
	timeout := time.Duration(step.Timeout) * time.Millisecond
	if timeout == 0 {
		timeout = 10 * time.Second
	}

	log.Info("Waiting for JSON response via event handler", "timeout", timeout)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Create a waiter for this step
	waiter := &eventWaiter{
		rules:   step.Rules,
		channel: make(chan map[string]interface{}, 10),
	}

	// Register waiter
	stepCtx.waitersMutex.Lock()
	waiterID := stepCtx.nextWaiterID
	stepCtx.nextWaiterID++
	stepCtx.waiters[waiterID] = waiter
	stepCtx.waitersMutex.Unlock()

	// Ensure waiter is unregistered when done
	defer func() {
		stepCtx.waitersMutex.Lock()
		delete(stepCtx.waiters, waiterID)
		close(waiter.channel)
		stepCtx.waitersMutex.Unlock()
	}()

	// Wait for matching event or timeout
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("timeout waiting for valid response after %s", timeout)
	case message := <-waiter.channel:
		log.Info("Received matching event")

		// Write to output file if specified
		if step.OutputFile != "" {
			if err := writeResponseToFile(message, step.OutputFile, stepCtx.testFileDir); err != nil {
				log.Warn("Failed to write response to file", "error", err)
			}
		}

		return message, nil
	}
}

// executeSleep pauses execution for the specified duration.
func executeSleep(ctx context.Context, step TestStep) (map[string]interface{}, error) {
	duration := time.Duration(step.Duration) * time.Millisecond
	log.Info("Sleeping", "duration", duration)

	select {
	case <-time.After(duration):
		log.Info("Sleep completed")
		return map[string]interface{}{"slept": true}, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("sleep interrupted: %w", ctx.Err())
	}
}

// executeScreenshot captures and optionally compares a screenshot.
func executeScreenshot(ctx context.Context, conn streamer.Connection, step TestStep, stepCtx *stepContext) (map[string]interface{}, error) {
	if step.Filepath == "" {
		return nil, fmt.Errorf("filepath is required for screenshot action")
	}

	// Resolve screenshot path
	fullPath := step.Filepath
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(stepCtx.testFileDir, fullPath)
	}

	// Ensure directory exists
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	// Check if baseline exists
	baselineExists := fileExists(fullPath)

	// TODO: Add logic for generateBaseline flag

	log.Info("Taking screenshot", "path", fullPath)

	// Wait for video to be ready (5 second wait as in JS version)
	time.Sleep(5 * time.Second)

	// Capture screenshot
	screenshotData, err := conn.TakeScreenshot()
	if err != nil {
		return nil, fmt.Errorf("failed to capture screenshot: %w", err)
	}

	// Write to temporary file
	tempPath := fullPath + ".temp"
	if err := os.WriteFile(tempPath, screenshotData, 0644); err != nil {
		return nil, fmt.Errorf("failed to write screenshot: %w", err)
	}

	if baselineExists {
		// Compare with baseline
		maxThreshold := step.MaxThreshold
		if maxThreshold == 0 {
			maxThreshold = 5.0
		}

		comparison, err := compareImages(fullPath, tempPath, fullPath+".diff.png", maxThreshold)
		if err != nil {
			os.Remove(tempPath)
			return nil, fmt.Errorf("image comparison failed: %w", err)
		}

		if comparison.Match {
			log.Info("Images match perfectly - no visual changes detected")
			os.Remove(tempPath)
		} else if comparison.ExceedsThreshold {
			log.Warn("Visual differences detected", "message", comparison.Message)
			log.Info("Diff image saved", "path", fullPath+".diff.png")
			// Replace baseline with new image
			os.Rename(tempPath, fullPath)
			log.Info("Updated baseline image", "path", fullPath)
		} else {
			log.Info("Minor differences within threshold", "message", comparison.Message)
			os.Remove(tempPath)
		}

		return map[string]interface{}{
			"match":            comparison.Match,
			"difference":       comparison.Difference,
			"exceedsThreshold": comparison.ExceedsThreshold,
		}, nil
	} else {
		// No baseline exists, save as new baseline
		os.Rename(tempPath, fullPath)
		log.Info("New baseline screenshot saved", "path", fullPath)
		return map[string]interface{}{
			"baseline": true,
		}, nil
	}
}

// writeResponseToFile writes a JSON response to the specified file.
func writeResponseToFile(response interface{}, outputFile string, baseDir string) error {
	// Resolve file path
	fullPath := outputFile
	if !filepath.IsAbs(fullPath) {
		fullPath = filepath.Join(baseDir, fullPath)
	}

	// Ensure directory exists
	dir := filepath.Dir(fullPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	// Marshal to JSON with indentation
	jsonContent, err := json.MarshalIndent(response, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal response: %w", err)
	}

	// Write to file
	if err := os.WriteFile(fullPath, jsonContent, 0644); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}

	log.Info("Response written to file", "path", fullPath)
	return nil
}

// fileExists checks if a file exists and is not a directory.
func fileExists(filepath string) bool {
	info, err := os.Stat(filepath)
	if os.IsNotExist(err) {
		return false
	}
	return !info.IsDir()
}
