// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_kas

import (
	"time"

	kwtypes "github.com/nvidia/dante/src/dante/pkg/kitwebexerciser/types"
)

type TestResult struct {
	SessionID string
	RequestID string
	Success   bool
}

type Result struct {
	Tests map[string]TestResult
}

type Config struct {
	FrameCapture FrameCaptureConfig `yaml:"frame_capture"`
	Latency      LatencyConfig      `yaml:"latency"`
	Debug        DebugConfig        `yaml:"debug"`
	Cookies      []CookieConfig     `yaml:"cookies" helptext:"Optional cookies to set in the browser before opening the stream page. Useful for broker-mode auth/routing."`
	Skip         bool               `yaml:"skip" default:"false"`
	TestSpecs    []kwtypes.TestSpec `yaml:"test_specs" helptext:"Optional array of Kit web exerciser test specifications. Each test will be run against the stream connection."`
}

type CookieConfig struct {
	Name  string `yaml:"name" helptext:"Cookie name"`
	Value string `yaml:"value" helptext:"Cookie value"`
	Path  string `yaml:"path" default:"/" helptext:"Cookie path"`
}

type DebugConfig struct {
	Commands []string `yaml:"commands" helptext:"Commands to run on the remote kit application. Requires a couple custom extensions + cli args on the kit side. If those are missing, this won't cause a failure, but the command results won't appear in the logs."`
}

type LatencyConfig struct {
	Measure   bool          `yaml:"measure" helptext:"If true, enables click latency measures. Requires a couple custom extensions on the kit side. If those are missing, setting this to 'true' will cause the task to fail."`
	Threshold time.Duration `yaml:"threshold" default:"60s" helptext:"What is the maximum acceptable user input latency? Can be affected by local browser hiccups."`
	Samples   int           `yaml:"samples" default:"100" helptext:"The number of samples to take when testing latency"`
}

type FrameCaptureConfig struct {
	SkipInstall bool `yaml:"skip_install" default:"true" helptext:"If true, and CaptureFrame is true, skips the playwright install step before scraping the scene."`

	ClientID int `yaml:"client_id" helptext:"The ID to use in DANTE Debug app payloads. Helps match requests to responses in noisy logs."`

	OutputDir       string        `yaml:"output_dir" report:"true" default:"frames/" helptext:"The location to write the screenshot taken from the kit stream."`
	CaptureFrame    bool          `yaml:"capture_frame" helptext:"Set to true to enable capturing a frame from the kit stream via the web viewer"`
	CaptureDelay    time.Duration `yaml:"capture_delay" default:"5m" helptext:"The max time to wait before taking the screenshot after the page loads. Useful for testing big scenes at different time periods"`
	BakeDelay       time.Duration `yaml:"bake_delay" default:"60s" helptext:"How long to let the stream bake before we take the screenshot. Useful if you notice compression artifacts"`
	CaptureBrowsers []string      `yaml:"capture_browsers" default:"chromium,firefox" helptext:"A list of browsers to capture screenshots with."`

	CompareToGolden      *bool   `yaml:"compare_to_golden" default:"true" helptext:"If true (default), compare the captured frame against the golden image. Set false only when you explicitly want a capture with no scrutiny."`
	CompareTolerance     float64 `yaml:"compare_tolerance" default:"0.90" helptext:"Pixel squared-similarity score that must be met or exceeded for a successful compare"`
	FreqCompareTolerance float64 `yaml:"freq_compare_tolerance" default:"0.95" helptext:"DFT tile-match fraction that must be met or exceeded (shadow check alongside compare_tolerance). Same-scene scores ~1.0; different-scene scores <0.17. Set lower only after manually verifying the captured frame matches the golden."`
	GoldenPath           string  `yaml:"golden_path" path:"true" default:"golden.png" helptext:"The image to compare to the screenshot to know if the frames match"`

	SceneURL string `yaml:"scene_url" default:"" helptext:"If set, tries to use the web client to send a custom message to the kit application to load a non-default scene."`

	CollectSceneStats        bool          `yaml:"collect_scene_stats" default:"false" helptext:"If true, waits for the kit app to push its scene stats over the client data channel. Requires a custom extension on the kit side. If that is missing, setting this to 'true' will cause this task to fail."`
	CollectSceneStatsTimeout time.Duration `yaml:"collect_scene_stats_timeout" default:"1200s" helptext:"How long to wait for the scene activity report to arrived if 'collect_scene_stats' is true."`

	KitLogFile string `yaml:"kit_log_file" default:"" report:"true" helptext:"If set, smuggles Kit application logs over the WebRTC data channel and writes them to this file path (relative to reports/<timestamp>/)."`
}
