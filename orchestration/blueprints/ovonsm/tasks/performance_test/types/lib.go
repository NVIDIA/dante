// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package performance_test

import (
	"time"
)

type Result struct {
	// MacroResult contains the raw result from the command macro execution
	MacroResult string
	// ProcessedSamples contains the number of benchmark samples processed
	ProcessedSamples int
	// ExecutionDuration is the total time taken to execute the performance test
	ExecutionDuration time.Duration
	// We set SessionID client side
	// NVCF Assigns a request ID
	// The DANTE Proxy maps the session ID to the request ID below
	SessionID string
	RequestID string
}

type Config struct {
	Skip bool `yaml:"skip" default:"false" helptext:"Skip this task if true"`

	// CommandMacro configuration for executing performance tests
	CommandMacro CommandMacroConfig `yaml:"command_macro"`

	// InteractionLatency configuration for measuring E2E interaction latency
	InteractionLatency InteractionLatencyConfig `yaml:"interaction_latency"`

	// Browsers to test with (for web-based streaming tests)
	CaptureBrowsers []string `yaml:"capture_browsers" default:"chromium" helptext:"Browsers to use for performance testing"`

	// SkipInstall skips playwright installation if already installed
	SkipInstall bool `yaml:"skip_install" default:"true" helptext:"Skip Playwright installation step"`

	// ClientID for debug app payloads
	ClientID int `yaml:"client_id" default:"1" helptext:"The ID to use in DANTE Debug app payloads"`

	// CaptureDelay is how long to wait before starting the performance test
	CaptureDelay time.Duration `yaml:"capture_delay" default:"1m" helptext:"Wait time before starting the performance test"`

	// OutputDir is where to save any performance test results
	OutputDir string `yaml:"output_dir" path:"true" default:"reports/" helptext:"Directory to save performance test results"`

	// RTCStatsDur is the duration to collect RTC stats
	RTCStatsDur time.Duration `yaml:"rtc_stats_duration" default:"30s" helptext:"Duration to collect WebRTC statistics"`

	// RTCStatsTickRate is the sampling rate for RTC stats
	RTCStatsTickRate time.Duration `yaml:"rtc_stats_tick_rate" default:"1s" helptext:"Sampling rate for WebRTC statistics"`

	// SaveFirstFrameCapture controls whether to save the captured first frame to disk
	SaveFirstFrameCapture bool `yaml:"save_first_frame_capture" default:"true" helptext:"Save captured first frame as PNG file"`

	// BrowserFPS configuration for collecting FPS from browser console logs
	BrowserFPS BrowserFPSConfig `yaml:"browser_fps"`

	KitLogFile string `yaml:"kit_log_file" default:"" report:"true" helptext:"If set, smuggles Kit application logs over the WebRTC data channel and writes them to this file path (relative to reports/<timestamp>/)."`

	WaitBeforeFinish time.Duration `yaml:"wait_before_finish" default:"0s" helptext:"Wait time before finishing the performance test (useful for keeping the session alive for observation or debugging)"`
}

type CommandMacroConfig struct {
	ExecuteCommandMacro bool          `yaml:"execute_command_macro" default:"false" helptext:"Set to true to enable execute command macro"`
	CommandMacroName    string        `yaml:"command_macro_name" default:"none" helptext:"The name of the command macro to execute. If empty, the first available command macro is used."`
	CommandMacroPath    string        `yaml:"command_macro_path" path:"true" default:"" helptext:"Path to a local command macro JSON file. If set, this takes precedence over command_macro_name."`
	WaitTime            time.Duration `yaml:"wait_time" default:"10m" helptext:"The max time to wait before the command macro finishes."`
}

type InteractionLatencyConfig struct {
	Enabled              bool          `yaml:"enabled" default:"false" helptext:"Enable interaction latency measurement"`
	NumRuns              int           `yaml:"num_runs" default:"10" helptext:"Number of times to run the interaction latency test"`
	KeyPress             string        `yaml:"key_press" default:"F7" helptext:"Key combination to press for interaction test (e.g., 'F7', 'Control+n', 'F', 'Shift+a')"`
	DelayBeforeKeyPress  time.Duration `yaml:"delay_before_key_press" default:"5s" helptext:"Wait time before pressing key"`
	ChangeThreshold      float64       `yaml:"change_threshold" default:"0.90" helptext:"Image similarity threshold to detect change (lower = more sensitive, 0.90 = 10% difference)"`
	DetectionTimeout     time.Duration `yaml:"detection_timeout" default:"10s" helptext:"Maximum time to wait for screen change detection"`
	SaveDebugScreenshots bool          `yaml:"save_debug_screenshots" default:"false" helptext:"Save first and last screenshots from each run for debugging (interaction_debug_run1_baseline.png, etc)"`
}

type BrowserFPSConfig struct {
	Enabled            bool          `yaml:"enabled" default:"false" helptext:"Enable FPS measurement collection. Collects stream_browser_reported_fps (Ragnarok/RTC client FPS) and stream_kit_reported_fps (Kit application FPS) metrics, same as validate-application task"`
	CollectionDuration time.Duration `yaml:"collection_duration" default:"30s" helptext:"Duration to collect FPS measurements before interaction latency test"`
	DelayBeforeStart   time.Duration `yaml:"delay_before_start" default:"5s" helptext:"Wait time after macro execution before starting FPS collection"`
}
