// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines configuration types for the reconnection test task.
package types

import (
	"time"
)

// Result contains the results of a reconnection test run.
type Result struct {
	TotalRuns      int          `json:"total_runs" helptext:"Total number of reconnection test runs performed"`
	SuccessfulRuns int          `json:"successful_runs" helptext:"Number of runs that passed all validations"`
	FailedRuns     int          `json:"failed_runs" helptext:"Number of runs that failed one or more validations"`
	Baseline       BaselineData `json:"baseline" helptext:"Baseline performance metrics captured before reconnection tests"`
	Runs           []RunResult  `json:"runs" helptext:"Detailed results for each reconnection test run"`
	FailedRunsMsg  []string     `json:"failed_runs_messages" helptext:"Detailed failure messages for failed runs"`
}

// BaselineData contains the baseline performance metrics.
type BaselineData struct {
	AvgLatency    string  `json:"avg_latency" helptext:"Average user input latency in baseline measurement"`
	AverageKitFPS float64 `json:"average_kit_fps" helptext:"Average Kit application FPS in baseline measurement"`
	AverageRTCFPS float64 `json:"average_rtc_fps" helptext:"Average WebRTC streaming FPS in baseline measurement"`
}

// RunResult contains the results of a single reconnection test run.
type RunResult struct {
	RunNumber       int             `json:"run_number" helptext:"The run number (1-indexed)"`
	Success         bool            `json:"success" helptext:"Whether this run passed all validations"`
	AvgLatency      string          `json:"avg_latency" helptext:"Average user input latency after reconnection"`
	AverageKitFPS   float64         `json:"average_kit_fps" helptext:"Average Kit application FPS after reconnection"`
	AverageRTCFPS   float64         `json:"average_rtc_fps" helptext:"Average WebRTC streaming FPS after reconnection"`
	Validations     ValidationStats `json:"validations" helptext:"Validation results for latency and FPS checks"`
	FailureMessages []string        `json:"failure_messages,omitempty" helptext:"List of failure messages if the run failed"`
}

// ValidationStats contains the pass/fail status for each validation check.
type ValidationStats struct {
	LatencyPassed bool `json:"latency_passed" helptext:"Whether latency remained within tolerance"`
	KitFPSPassed  bool `json:"kit_fps_passed" helptext:"Whether Kit FPS remained within tolerance"`
	RTCFPSPassed  bool `json:"rtc_fps_passed" helptext:"Whether RTC FPS remained within tolerance"`
}

// Config contains the configuration for the reconnection test task.
type Config struct {
	KAS  KASConfig `yaml:"kas"`
	Skip bool      `yaml:"skip" default:"false"`
}

// KASConfig contains Kit Application Streaming specific configuration.
type KASConfig struct {
	ApplicationsURL     string                  `yaml:"applications_url" default:"http://localhost:10556" helptext:"Applications API URL"`
	StreamingManagerURL string                  `yaml:"streaming_manager_url" default:"http://localhost:10555" helptext:"Streaming Manager URL"`
	Runs                int                     `yaml:"runs" default:"10" helptext:"Number of times to run the reconnection test."`
	Latency             LatencyConfig           `yaml:"latency"`
	FPS                 FPSConfig               `yaml:"fps"`
	NetworkDisruption   NetworkDisruptionConfig `yaml:"network_disruption"`
}

// LatencyConfig contains latency measurement and validation configuration.
type LatencyConfig struct {
	Threshold          time.Duration `yaml:"threshold" default:"5s" helptext:"What is the maximum acceptable user input latency? Can be affected by local browser hiccups."`
	Duration           time.Duration `yaml:"duration" default:"3s" helptext:"How long to measure latency for."`
	Samples            int           `yaml:"samples" default:"1" helptext:"Number of times to measure latency."`
	DegradationPercent float64       `yaml:"degradation_percent" default:"15.0" helptext:"Acceptable latency increase after reconnection as a percentage (e.g., 15.0 allows up to 15% increase from baseline)."`
}

// FPSConfig contains FPS measurement and validation configuration.
type FPSConfig struct {
	Duration             time.Duration `yaml:"duration" default:"3s" helptext:"How long to measure FPS for."`
	DegradationPercent   float64       `yaml:"degradation_percent" default:"15.0" helptext:"Acceptable FPS decrease after reconnection as a percentage (e.g., 15.0 allows up to 15% decrease from baseline)."`
	StabilizationWait    time.Duration `yaml:"stabilization_wait" default:"5s" helptext:"Time to wait after reconnection for stream to stabilize before measuring FPS."`
	MeasurementRetries   int           `yaml:"measurement_retries" default:"3" helptext:"Number of times to retry FPS measurement if no samples are collected."`
	MeasurementRetryWait time.Duration `yaml:"measurement_retry_wait" default:"2s" helptext:"Time to wait between FPS measurement retry attempts."`
}

// NetworkDisruptionConfig contains network disruption simulation configuration.
type NetworkDisruptionConfig struct {
	DisconnectDuration time.Duration `yaml:"disconnect_duration" default:"5s" helptext:"How long to simulate network disconnection."`
	ReconnectTimeout   time.Duration `yaml:"reconnect_timeout" default:"30s" helptext:"Maximum time to wait for automatic reconnection."`
}
