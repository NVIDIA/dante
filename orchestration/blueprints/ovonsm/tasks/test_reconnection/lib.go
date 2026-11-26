// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package test_reconnection implements a Dante task for testing network reconnection resilience.
// It simulates network disruptions and validates that streaming performance remains within acceptable thresholds.
package test_reconnection

import (
	"context"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/test_reconnection/types"
)

const (
	// TaskName is the identifier for the reconnection test task.
	TaskName    = "test-reconnection"
	Description = "Test network reconnection resilience"
)

// Task implements the reconnection test workflow for Dante.
type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

// StreamStats contains performance metrics for a streaming session.
type StreamStats struct {
	AvgLatency time.Duration
	FPS        streamer.MeasureAverageFPSResponse
}

// InitTask initializes the reconnection test task with the provided workflow configuration.
func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: conf,
		conf:         conf.Tasks.TestReconnection,
		clients:      conf.Clients(),
	}
	return t, nil
}

// Run executes the reconnection test workflow.
// It establishes a baseline, then simulates network disruptions multiple times
// and validates that performance remains within acceptable thresholds.
func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: ReconnectionTest skipped")
		return r, nil
	}

	stream, ctx, initErr := t.initStream()
	if initErr != nil {
		return r, fmt.Errorf("failed to init stream: %w", initErr)
	}
	defer stream.Close()
	defer stats.StopTrace(ctx, stats.Attribute{})

	baseline, baselineErr := t.captureStreamStats(stream, ctx, "test-reconnection-baseline", 0)
	if baselineErr != nil {
		return r, baselineErr
	}

	// Initialize result structure
	result := types.Result{
		TotalRuns: t.conf.KAS.Runs,
		Baseline: types.BaselineData{
			AvgLatency:    baseline.AvgLatency.String(),
			AverageKitFPS: baseline.FPS.AverageKitFPS,
			AverageRTCFPS: baseline.FPS.AverageRTCFPS,
		},
		Runs: make([]types.RunResult, 0, t.conf.KAS.Runs),
	}

	var failedRuns []string
	successCount := 0

	for i := 0; i < t.conf.KAS.Runs; i++ {
		runNum := i + 1
		log.Notice(fmt.Sprintf("Starting reconnection test run %d/%d...", runNum, t.conf.KAS.Runs))
		streamStats, reconErr := t.simulateDisconnectionAndReconnection(stream, ctx, runNum)
		if reconErr != nil {
			// Don't abort - record the failure and continue with remaining runs
			failMsg := fmt.Sprintf("Run %d/%d FAILED: error during reconnection test: %v", runNum, t.conf.KAS.Runs, reconErr)
			log.Error(failMsg)
			failedRuns = append(failedRuns, failMsg)

			// Record the failed run in results
			runResult := types.RunResult{
				RunNumber:       runNum,
				Success:         false,
				AvgLatency:      "N/A",
				AverageKitFPS:   0,
				AverageRTCFPS:   0,
				FailureMessages: []string{failMsg},
				Validations: types.ValidationStats{
					LatencyPassed: false,
					KitFPSPassed:  false,
					RTCFPSPassed:  false,
				},
			}
			result.Runs = append(result.Runs, runResult)
			continue
		}

		// Initialize run result
		runResult := types.RunResult{
			RunNumber:       runNum,
			AvgLatency:      streamStats.AvgLatency.String(),
			AverageKitFPS:   streamStats.FPS.AverageKitFPS,
			AverageRTCFPS:   streamStats.FPS.AverageRTCFPS,
			FailureMessages: []string{},
			Validations: types.ValidationStats{
				LatencyPassed: true,
				KitFPSPassed:  true,
				RTCFPSPassed:  true,
			},
		}

		var runFailed bool

		// Validate latency degradation from baseline
		maxLatency := baseline.AvgLatency + time.Duration(float64(baseline.AvgLatency)*(t.conf.KAS.Latency.DegradationPercent/100.0))
		if streamStats.AvgLatency > maxLatency {
			failMsg := fmt.Sprintf("user input latency increased beyond tolerance: %v is greater than %v (baseline: %v, tolerance: %.1f%%)", streamStats.AvgLatency, maxLatency, baseline.AvgLatency, t.conf.KAS.Latency.DegradationPercent)
			log.Error(fmt.Sprintf("Run %d/%d FAILED: %s", runNum, t.conf.KAS.Runs, failMsg))
			runResult.Validations.LatencyPassed = false
			t.appendFailureMessage(&runResult, failMsg)
			runFailed = true
		}

		// Validate Kit FPS
		minKitFPS := baseline.FPS.AverageKitFPS * (1.0 - t.conf.KAS.FPS.DegradationPercent/100.0)
		if streamStats.FPS.AverageKitFPS < minKitFPS {
			failMsg := fmt.Sprintf("kit FPS decreased beyond tolerance: %v is less than %v (baseline: %v, tolerance: %.1f%%)", streamStats.FPS.AverageKitFPS, minKitFPS, baseline.FPS.AverageKitFPS, t.conf.KAS.FPS.DegradationPercent)
			log.Error(fmt.Sprintf("Run %d/%d FAILED: %s", runNum, t.conf.KAS.Runs, failMsg))
			runResult.Validations.KitFPSPassed = false
			t.appendFailureMessage(&runResult, failMsg)
			runFailed = true
		}

		// Validate RTC FPS
		minRTCFPS := baseline.FPS.AverageRTCFPS * (1.0 - t.conf.KAS.FPS.DegradationPercent/100.0)
		if streamStats.FPS.AverageRTCFPS < minRTCFPS {
			failMsg := fmt.Sprintf("rtc FPS decreased beyond tolerance: %v is less than %v (baseline: %v, tolerance: %.1f%%)", streamStats.FPS.AverageRTCFPS, minRTCFPS, baseline.FPS.AverageRTCFPS, t.conf.KAS.FPS.DegradationPercent)
			log.Error(fmt.Sprintf("Run %d/%d FAILED: %s", runNum, t.conf.KAS.Runs, failMsg))
			runResult.Validations.RTCFPSPassed = false
			t.appendFailureMessage(&runResult, failMsg)
			runFailed = true
		}

		if runFailed {
			runResult.Success = false
			combinedMsg := fmt.Sprintf("Run %d/%d FAILED: %s", runNum, t.conf.KAS.Runs,
				t.combineFailureMessages(runResult.FailureMessages))
			failedRuns = append(failedRuns, combinedMsg)
		} else {
			runResult.Success = true
			log.Notice(fmt.Sprintf("Run %d/%d PASSED: All checks within tolerance", runNum, t.conf.KAS.Runs))
			successCount++
		}

		result.Runs = append(result.Runs, runResult)
	}

	// Finalize result
	result.SuccessfulRuns = successCount
	result.FailedRuns = result.TotalRuns - result.SuccessfulRuns
	result.FailedRunsMsg = failedRuns

	// Record summary metrics that will be included in stats.json
	metricsCtx := context.Background()

	// Record total runs
	totalRunsGauge := stats.NewGauge("test_reconnection_total_runs",
		stats.WithDescription("Total number of reconnection test runs performed"),
		stats.WithUnits("runs"))
	totalRunsGauge.Record(metricsCtx, float64(result.TotalRuns))

	// Record successful runs
	successfulRunsGauge := stats.NewGauge("test_reconnection_successful_runs",
		stats.WithDescription("Number of successful reconnection test runs"),
		stats.WithUnits("runs"))
	successfulRunsGauge.Record(metricsCtx, float64(result.SuccessfulRuns))

	// Record failed runs
	failedRunsGauge := stats.NewGauge("test_reconnection_failed_runs",
		stats.WithDescription("Number of failed reconnection test runs"),
		stats.WithUnits("runs"))
	failedRunsGauge.Record(metricsCtx, float64(result.FailedRuns))

	// Record latency degradation tolerance
	latencyDegradationGauge := stats.NewGauge("test_reconnection_latency_degradation_percent",
		stats.WithDescription("Configured latency degradation tolerance percentage"),
		stats.WithUnits("percent"))
	latencyDegradationGauge.Record(metricsCtx, t.conf.KAS.Latency.DegradationPercent)

	// Record FPS degradation tolerance
	fpsDegradationGauge := stats.NewGauge("test_reconnection_fps_degradation_percent",
		stats.WithDescription("Configured FPS degradation tolerance percentage"),
		stats.WithUnits("percent"))
	fpsDegradationGauge.Record(metricsCtx, t.conf.KAS.FPS.DegradationPercent)

	// Record distributions of performance metrics across all runs
	kitFPSHistogram := stats.NewHistogram("test_reconnection_kit_fps_distribution",
		stats.WithDescription("Distribution of Kit FPS values across all reconnection test runs"),
		stats.WithUnits("fps"))

	rtcFPSHistogram := stats.NewHistogram("test_reconnection_rtc_fps_distribution",
		stats.WithDescription("Distribution of RTC FPS values across all reconnection test runs"),
		stats.WithUnits("fps"))

	latencyHistogram := stats.NewHistogram("test_reconnection_latency_distribution",
		stats.WithDescription("Distribution of latency values across all reconnection test runs"),
		stats.WithUnits("s"))

	// Record each run's metrics into the histograms
	for _, run := range result.Runs {
		// Only record metrics from runs that have valid measurements (not N/A)
		if run.Success || run.AvgLatency != "N/A" {
			kitFPSHistogram.Record(metricsCtx, run.AverageKitFPS)
			rtcFPSHistogram.Record(metricsCtx, run.AverageRTCFPS)

			// Parse latency duration and convert to seconds
			if run.AvgLatency != "N/A" {
				latency, err := time.ParseDuration(run.AvgLatency)
				if err == nil {
					latencySeconds := latency.Seconds()
					latencyHistogram.Record(metricsCtx, latencySeconds)
				}
			}
		}
	}

	// Store result in workflow results
	r.TestReconnection = &result

	// Report final results
	if result.FailedRuns > 0 {
		// Log each failure message individually for better console readability
		log.Error(fmt.Sprintf("%d/%d Reconnection tests failed:", result.FailedRuns, t.conf.KAS.Runs))
		for _, failMsg := range failedRuns {
			log.Error(fmt.Sprintf("  - %s", failMsg))
		}
		return r, fmt.Errorf("%d/%d reconnection tests failed", result.FailedRuns, t.conf.KAS.Runs)
	}

	log.Notice(fmt.Sprintf("%d/%d Reconnection tests completed successfully", successCount, t.conf.KAS.Runs))
	return r, nil
}

// appendFailureMessage appends a failure message to the run result.
func (t Task) appendFailureMessage(runResult *types.RunResult, msg string) {
	runResult.FailureMessages = append(runResult.FailureMessages, msg)
}

// combineFailureMessages combines multiple failure messages into a single readable string.
func (t Task) combineFailureMessages(messages []string) string {
	if len(messages) == 0 {
		return ""
	}
	if len(messages) == 1 {
		return messages[0]
	}
	// For multiple messages, join with "; "
	result := messages[0]
	for i := 1; i < len(messages); i++ {
		result += "; " + messages[i]
	}
	return result
}

// initStream initializes a stream connection for the test.
func (t Task) initStream() (streamer.Connection, context.Context, error) {
	ctx := stats.StartTrace("kit_frame_capture",
		stats.WithDescription("Time to capture the frame from the kit stream"),
		stats.WithTraceUnit("ms"))

	// Connect to the stream with automatic reconnection enabled
	page := streamer.GetLink(t.workflowConf, streamer.GetLinkRequest{
		MaxReconnects: 10, // Allow up to 10 reconnection attempts
	})
	stream, err1 := streamer.CreateStreamConnection(ctx, streamer.StreamConnectionRequest{
		URL:     page,
		Browser: streamer.BrowserChromium,
	})
	if err1 != nil {
		return nil, ctx, fmt.Errorf("failed to connect to stream: %w", err1)
	}

	return stream, ctx, nil
}

// captureStreamStats measures and captures latency and FPS statistics from the stream.
func (t Task) captureStreamStats(s streamer.Connection, ctx context.Context, descriptor string, runNumber int) (StreamStats, error) {
	maxRetries := t.conf.KAS.FPS.MeasurementRetries
	retryWait := t.conf.KAS.FPS.MeasurementRetryWait

	// Measure latency first (this usually works fine)
	log.Notice("Measuring user input latency...")
	latencyOut, err := s.MeasureInputLatency(ctx, streamer.MeasureInputLatencyRequest{
		TestDur: t.conf.KAS.Latency.Duration,
		Samples: t.conf.KAS.Latency.Samples,
	})
	if err != nil {
		return StreamStats{}, fmt.Errorf("failed to measure input latency: %w", err)
	}
	avgLatency := latencyOut.AverageLatency
	threshold := t.conf.KAS.Latency.Threshold

	// Collect all measurement errors
	var measurementErrors []error

	if avgLatency > threshold {
		err := fmt.Errorf("user input latency exceeded absolute threshold: %v > %v", avgLatency, threshold)
		measurementErrors = append(measurementErrors, err)
		log.Error(err.Error() + " (continuing with FPS measurements)")
	} else {
		log.Notice(fmt.Sprintf("user input latency passed: %v <= %v", avgLatency, threshold))
	}

	// Measure FPS with retry logic and availability check
	var fpsOut streamer.MeasureAverageFPSResponse
	var lastErr error

	// Create attributes to tag this measurement
	attrs := []stats.Attribute{
		{Key: "descriptor", Value: descriptor},
		{Key: "run", Value: runNumber},
	}

	for attempt := 1; attempt <= maxRetries; attempt++ {
		if attempt > 1 {
			log.Notice(fmt.Sprintf("Waiting %v before FPS measurement retry %d/%d...", retryWait, attempt, maxRetries))
			time.Sleep(retryWait)
		}

		// Check FPS availability before attempting measurement
		log.Notice(fmt.Sprintf("Checking FPS availability (attempt %d/%d)...", attempt, maxRetries))
		available := s.CheckFPSAvailability(ctx, 3*time.Second)
		if !available {
			log.Warn(fmt.Sprintf("FPS messages not yet available on attempt %d/%d", attempt, maxRetries))
			if attempt < maxRetries {
				continue // Skip measurement and retry after waiting
			}
		}

		log.Notice(fmt.Sprintf("Measuring FPS (attempt %d/%d) [descriptor=%s, run=%d]...", attempt, maxRetries, descriptor, runNumber))
		// Create attributes with attempt number for this measurement
		measurementAttrs := append(attrs, stats.Attribute{Key: "attempt", Value: attempt})
		fpsOut, lastErr = s.MeasureAverageFPS(ctx, streamer.MeasureAverageFPSRequest{
			Duration:   t.conf.KAS.FPS.Duration,
			Attributes: measurementAttrs,
		})

		if lastErr == nil {
			log.Notice(fmt.Sprintf("FPS measurement successful on attempt %d/%d", attempt, maxRetries))
			stats := StreamStats{
				AvgLatency: avgLatency,
				FPS:        fpsOut,
			}
			// Return stats with any measurement errors that occurred
			if len(measurementErrors) > 0 {
				var combinedErr error
				for i, err := range measurementErrors {
					if i == 0 {
						combinedErr = err
					} else {
						combinedErr = fmt.Errorf("%w; %v", combinedErr, err)
					}
				}
				return stats, combinedErr
			}
			return stats, nil
		}

		log.Warn(fmt.Sprintf("FPS measurement attempt %d/%d failed: %v", attempt, maxRetries, lastErr))
	}

	return StreamStats{}, fmt.Errorf("failed to measure FPS after %d attempts: %w", maxRetries, lastErr)
}

// simulateDisconnectionAndReconnection simulates a network disruption and measures post-reconnection stats.
func (t Task) simulateDisconnectionAndReconnection(s streamer.Connection, ctx context.Context, runNumber int) (StreamStats, error) {
	// Simulate network disruption and automatic reconnection
	log.Notice("Simulating network disruption...")
	err1 := s.SimulateNetworkDisruption(ctx, streamer.SimulateNetworkDisruptionRequest{
		DisconnectDuration: t.conf.KAS.NetworkDisruption.DisconnectDuration,
		ReconnectTimeout:   t.conf.KAS.NetworkDisruption.ReconnectTimeout,
	})
	if err1 != nil {
		return StreamStats{}, fmt.Errorf("failed to simulate network disruption: %w", err1)
	}

	// Give the stream a moment to stabilize after reconnection
	stabilizationWait := t.conf.KAS.FPS.StabilizationWait
	log.Notice(fmt.Sprintf("Stream reconnected, waiting %v for stabilization...", stabilizationWait))
	time.Sleep(stabilizationWait)

	// Capture stream stats after reconnection
	streamStats, err2 := t.captureStreamStats(s, ctx, "test-reconnection-post_reconnection", runNumber)
	// Return stats even if there's a latency threshold error - the caller will handle it
	// Only return empty stats if we completely failed to measure (err2 would wrap an FPS measurement error)
	return streamStats, err2
}

// GetName returns the name of the task.
func (t Task) GetName() string {
	return TaskName
}
