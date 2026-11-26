// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package performance_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/imdiff"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/proxy"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/pkg/uuid"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/performance_test/types"
)

const (
	TaskName    = "performance-test"
	Description = "Runs performance tests (TTFF, latency, FPS)"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: conf,
		conf:         conf.Tasks.PerformanceTest,
		clients:      conf.Clients(),
	}

	// Check if the task should be skipped for unsupported environments
	switch conf.Global.Environment {
	case tasks.EnvironmentNVCF, tasks.EnvironmentNVCFBYOC:
	default:
		t.conf.Skip = true
		log.Notice("PerformanceTest not implemented for environment", "env", conf.Global.Environment)
		return t, nil
	}

	return t, nil
}

func loadProxy(r tasks.WorkflowResults) (*proxy.NVCFProxy, bool) {
	if activeProxy := r.TaskResultValue("start-dante-proxy", "Proxy"); activeProxy != nil {
		p, ok := activeProxy.(*proxy.NVCFProxy)
		if ok {
			return p, true
		}
	}
	if r.CreateNvcfFunction == nil || r.CreateNvcfFunction.Proxy == nil {
		return nil, false
	}
	p, ok := r.CreateNvcfFunction.Proxy.(*proxy.NVCFProxy)
	if !ok {
		return nil, false
	}
	return p, ok
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip {
		log.Notice("OK: PerformanceTest skipped")
		return r, nil
	}

	// Start timing the entire performance test
	startTime := time.Now()
	ctx := stats.StartTrace("performance_test_execution",
		stats.WithDescription("Duration of performance test execution"),
		stats.WithTraceUnit("s"))
	defer func() {
		// Closure so the outcome attribute is read at return time, not at defer time.
		stats.StopTrace(ctx,
			stats.Attribute{Key: "task", Value: TaskName},
			stats.Attribute{Key: "outcome", Value: streamer.LastAttemptOutcome()})
	}()

	log.Notice("Starting performance test...")

	result := types.Result{}
	r.PerformanceTest = &result

	// Test interaction latency BEFORE command macro
	var stream streamer.Connection

	if len(t.conf.CaptureBrowsers) == 0 {
		return r, fmt.Errorf("%w: no browsers configured for performance test", ErrConfigInvalid)
	}

	browser := streamer.Browser(t.conf.CaptureBrowsers[0])

	// Get streaming connection for interaction test
	sessionID := uuid.NewStringForKey(fmt.Sprintf("performance-test:session:%s", browser))
	result.SessionID = sessionID
	page := streamer.GetLink(t.workflowConf, streamer.GetLinkRequest{
		MaxReconnects: 0,
		SessionID:     sessionID,
	})

	streamConn, connectionDuration, err := t.prewarmConnection(ctx, page, browser)
	// Try to get request id from NVCF Proxy even if we failed to prewarm connection
	var p *proxy.NVCFProxy
	p, ok := loadProxy(r)
	if !ok || p == nil {
		log.Warn("No NVCF Proxy found, skipping request ID collection")
	} else {
		reqID, ok := p.GetReqID(sessionID)
		if ok {
			result.RequestID = reqID
		} else {
			log.Warn("No RequestID found for session", "sessionID", sessionID)
		}
	}
	if err != nil {
		return r, fmt.Errorf("%w: failed to prewarm connection: %w", ErrConnectionFailed, err)
	}
	err = t.measureFirstFrameCapture(ctx, browser, streamConn, connectionDuration)
	if err != nil {
		return r, fmt.Errorf("%w: failed to measure first frame capture: %w", ErrFirstFrameFailed, err)
	}
	stream = streamConn

	// Measure time to first input response using prewarmed connection
	err = t.measureFirstInputResponse(ctx, stream, browser)
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to measure first input response: %s", err))
	}

	// Execute the performance test (command macro) - reuse existing stream connection
	if t.conf.CommandMacro.ExecuteCommandMacro {
		if stream == nil {
			return r, fmt.Errorf("%w: stream connection not available for command macro execution", ErrConnectionFailed)
		}

		log.Notice("[COMMAND_MACRO] Executing command macro on stream connection")
		macroResult, err := t.executeMacroOnStream(ctx, stream)
		if err != nil {
			log.Error(fmt.Sprintf("[COMMAND_MACRO] Command macro execution failed: %s", err))
			return r, fmt.Errorf("%w: %w", ErrMacroFailed, err)
		}

		result.MacroResult = macroResult.MacroResult
		result.ProcessedSamples = macroResult.ProcessedSamples

		// Check for error result from macro
		if macroResult.MacroResult == "ERROR" {
			log.Error("[COMMAND_MACRO] Command macro returned ERROR status")
			return r, fmt.Errorf("%w: command macro returned ERROR status", ErrMacroFailed)
		}

		if macroResult.MacroResult == "NO_SAMPLES" || macroResult.MacroResult == "NO_DATA" {
			log.Warn(fmt.Sprintf("[COMMAND_MACRO] Macro completed with result: %s - Stage may have failed to load or no samples were collected", macroResult.MacroResult))
		} else {
			log.Notice(fmt.Sprintf("[COMMAND_MACRO] Command macro completed. Result: %s", macroResult.MacroResult))
		}

		if macroResult.ProcessedSamples > 0 {
			log.Notice(fmt.Sprintf("[COMMAND_MACRO] Successfully processed %d benchmark samples", macroResult.ProcessedSamples))
		}
	} else {
		log.Warn("CommandMacro execution is disabled. No performance test was run.")
	}

	// Measure browser FPS BEFORE interaction latency test
	if t.conf.BrowserFPS.Enabled && stream != nil {
		err := t.measureBrowserFPS(ctx, stream)
		if err != nil {
			log.Warn(fmt.Sprintf("Browser FPS measurement failed: %s", err))
		}
	}

	// Measure interaction latency AFTER command macro
	if t.conf.InteractionLatency.Enabled && stream != nil {
		err := t.measureInteractionLatencyMultipleRuns(ctx, stream)
		if err != nil {
			log.Warn(fmt.Sprintf("Interaction latency measurement failed: %s", err))
		}
	}

	// Wait before finishing if configured (useful for keeping session alive)
	if t.conf.WaitBeforeFinish > 0 {
		log.Notice(fmt.Sprintf("Waiting %s before finishing test...", t.conf.WaitBeforeFinish))
		time.Sleep(t.conf.WaitBeforeFinish)
		log.Notice("Wait completed, finishing test")
	}

	// Clean up stream connection
	if stream != nil {
		defer stream.Close()
	}

	result.ExecutionDuration = time.Since(startTime)
	log.Notice(fmt.Sprintf("Performance test completed in %s", result.ExecutionDuration))

	return r, nil
}

// prepareMacroRequest prepares the macro execution request from configuration
func (t Task) prepareMacroRequest() (*streamer.ExecuteMacroRequest, error) {
	macroReq := streamer.ExecuteMacroRequest{
		WaitTime: t.conf.CommandMacro.WaitTime,
	}

	// Check if a macro JSON file path is provided
	if t.conf.CommandMacro.CommandMacroPath != "" {
		log.Notice(fmt.Sprintf("Reading command macro from file: %s", t.conf.CommandMacro.CommandMacroPath))
		macroJSON, err := os.ReadFile(t.conf.CommandMacro.CommandMacroPath)
		if err != nil {
			return nil, fmt.Errorf("failed to read command macro file: %w", err)
		}
		macroReq.MacroJSON = string(macroJSON)
		macroReq.MacroPath = t.conf.CommandMacro.CommandMacroPath
		log.Notice(fmt.Sprintf("Loaded command macro JSON (%d bytes)", len(macroJSON)))
	} else if t.conf.CommandMacro.CommandMacroName != "" {
		log.Notice(fmt.Sprintf("Executing command macro by name: %s", t.conf.CommandMacro.CommandMacroName))
		macroReq.MacroName = t.conf.CommandMacro.CommandMacroName
	} else {
		return nil, fmt.Errorf("either command_macro_name or command_macro_path must be specified")
	}

	return &macroReq, nil
}

// executeMacroOnStream executes command macro on existing stream connection
func (t Task) executeMacroOnStream(ctx context.Context, stream streamer.Connection) (*streamer.ExecuteMacroResponse, error) {
	traceCtx := stats.StartTrace("execute_command_macro",
		stats.WithDescription("Time to execute command macro for performance test"),
		stats.WithTraceUnit("s"))
	defer stats.StopTrace(traceCtx, stats.Attribute{})

	macroReq, err := t.prepareMacroRequest()
	if err != nil {
		return nil, err
	}

	response, err := stream.ExecuteMacro(ctx, *macroReq)
	if err != nil {
		return nil, fmt.Errorf("failed to execute command macro: %w", err)
	}

	log.Notice("Command macro completed successfully on reused connection")

	return &response, nil
}

func (t Task) prewarmConnection(ctx context.Context, page string, browser streamer.Browser) (streamer.Connection, time.Duration, error) {
	// Step 1: Create stream connection (WebRTC negotiation + browser setup)
	connectionStart := time.Now()
	connTrace := stats.StartTrace("prewarmed_connection",
		stats.WithDescription("Time to establish WebRTC connection (browser startup, page load, ICE negotiation, stream ready)"),
		stats.WithTraceUnit("ms"))

	stream, err := streamer.CreateStreamConnection(ctx, streamer.StreamConnectionRequest{
		URL:            page,
		Browser:        browser,
		PageWaitDur:    t.conf.CaptureDelay, // Timeout for stream to be ready
		SkipInstall:    t.conf.SkipInstall,
		ClientID:       t.conf.ClientID,
		ViewportWidth:  t.workflowConf.Global.Streamer.Width,
		ViewportHeight: t.workflowConf.Global.Streamer.Height,
		KitLogFile:     t.conf.KitLogFile,
	})
	if err != nil {
		stats.StopTrace(connTrace, stats.Attribute{Key: "success", Value: false})
		return nil, 0, fmt.Errorf("failed to create stream connection: %w", err)
	}
	connectionDuration := time.Since(connectionStart)
	stats.StopTrace(connTrace, stats.Attribute{Key: "browser", Value: string(browser)})
	return stream, connectionDuration, nil
}

func (t Task) measureFirstFrameCapture(ctx context.Context, browser streamer.Browser, stream streamer.Connection, connectionDuration time.Duration) (err error) {
	// Step 2: Capture first frame (bake + render + capture)
	captureStart := time.Now()
	renderTrace := stats.StartTrace("first_frame_render",
		stats.WithDescription("Time to render and capture first frame (bake delay, rendering, transmission, capture)"),
		stats.WithTraceUnit("ms"))

	image, err := stream.ScrapeWebView(ctx, streamer.ScrapeViewRequest{
		SkipDomSelect:    false, // Capture remote-video element only
		DomElement:       "#remote-video",
		BakeDelay:        0, // No delay for immediate capture
		RTCStatsDur:      1 * time.Nanosecond,
		RTCStatsTickRate: 1 * time.Nanosecond,
	})
	if err != nil {
		stats.StopTrace(renderTrace, stats.Attribute{Key: "success", Value: false})
		return fmt.Errorf("failed to capture frame: %w", err)
	}

	// [StreamResolution] Log requested viewport and actual captured screenshot resolution
	bounds := image.Bounds()
	log.Notice(fmt.Sprintf("[StreamResolution] Viewport requested: %dx%d",
		t.workflowConf.Global.Streamer.Width,
		t.workflowConf.Global.Streamer.Height))
	log.Notice(fmt.Sprintf("[StreamResolution] Screenshot captured: %dx%d",
		bounds.Dx(), bounds.Dy()))

	// Log RTC inbound video dimensions immediately after screenshot
	err = t.logRTCInboundVideoDims(ctx, stream)
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to log RTC inbound video dims: %s", err))
	}

	captureDuration := time.Since(captureStart)
	stats.StopTrace(renderTrace, stats.Attribute{Key: "browser", Value: string(browser)})

	// Collect RTC stats separately (not included in TTFF measurement)
	log.Notice(fmt.Sprintf("Collecting RTC stats for %s", t.conf.RTCStatsDur))
	rtcStart := time.Now()

	rtcReq := streamer.ScrapeViewRequest{
		SkipDomSelect:    true,
		RTCStatsDur:      t.conf.RTCStatsDur,
		RTCStatsTickRate: t.conf.RTCStatsTickRate,
	}
	_, err = stream.ScrapeWebView(ctx, rtcReq)
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to collect RTC stats: %s", err))
	} else {
		log.Notice(fmt.Sprintf("RTC stats collected in %.2f s", time.Since(rtcStart).Seconds()))
	}

	// Record total time to first frame (excluding file save overhead)
	totalDuration := connectionDuration + captureDuration
	totalTrace := stats.StartTrace("time_to_first_frame",
		stats.WithDescription("Total TTFF from stream request to first visible frame (prewarmed_connection + first_frame_render)"),
		stats.WithTraceUnit("ms"))
	stats.StopTrace(totalTrace, stats.Attribute{Key: "browser", Value: string(browser)})

	// Create a gauge to record the total duration value
	totalGauge := stats.NewGauge("time_to_first_frame_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Total TTFF from stream request to first visible frame (prewarmed_connection + first_frame_render)"))
	totalGauge.Record(ctx, totalDuration.Seconds()*1000, stats.Attribute{Key: "browser", Value: string(browser)})

	// Summary
	log.Notice(fmt.Sprintf("Time to first frame: %.2f ms (connection: %.0f ms, render: %.0f ms)",
		totalDuration.Seconds()*1000,
		connectionDuration.Seconds()*1000,
		captureDuration.Seconds()*1000))

	// Save captured frame to reports directory if enabled (not included in metrics)
	if t.conf.SaveFirstFrameCapture {
		body := bytes.NewBuffer(make([]byte, 0))
		err = png.Encode(body, image)
		if err != nil {
			return fmt.Errorf("failed to encode image: %w", err)
		}

		reportsDir := t.conf.OutputDir
		err = utils.MkdirAllWorldReadable(reportsDir)
		if err != nil {
			return fmt.Errorf("failed to create reports directory: %w", err)
		}

		outPath := filepath.Join(reportsDir, fmt.Sprintf("%s_first_frame.png", browser))
		err = utils.WriteFileWorldReadable(outPath, body.Bytes())
		if err != nil {
			return fmt.Errorf("failed to save captured frame: %w", err)
		}
		log.Info(fmt.Sprintf("First frame saved to %s", outPath))
	}

	return nil
}

// measureFirstInputResponse measures time from user input to visual change using prewarmed connection
func (t Task) measureFirstInputResponse(ctx context.Context, stream streamer.Connection, browser streamer.Browser) error {
	log.Notice("Measuring time to first input response...")

	// Measure interaction latency (no delay before key press)
	start := time.Now()
	err := t.measureInteractionLatency(ctx, stream, 0, true)
	firstInputResponseTime := time.Since(start)

	if err != nil {
		return err
	}

	// Record the metric
	gauge := stats.NewGauge("time_to_first_input_response_on_prewarmed_connection_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Time to first input response using prewarmed connection (input to visual change)"))
	gauge.Record(ctx, firstInputResponseTime.Seconds()*1000, stats.Attribute{Key: "browser", Value: string(browser)})

	log.Notice(fmt.Sprintf("First input response measurement completed successfully: %.2f ms", firstInputResponseTime.Seconds()*1000))
	return nil
}

func (t Task) GetName() string {
	return TaskName
}

// screenshotSample represents a captured screenshot with timing information
type screenshotSample struct {
	index           int
	tickedAt        time.Time
	takenAt         time.Time
	captureDuration time.Duration
	screenshot      []byte
	err             error
}

// interactionTimingResult holds timing measurements from interaction test
type interactionTimingResult struct {
	baselineCaptureTime time.Duration
	keyPressTime        time.Duration
	detectionTime       time.Duration
	pureLatency         time.Duration
	captureDuration     time.Duration
	screenshotCount     int
	similarity          float64
	runIndex            int
}

// normalizeKeyName converts key combination to metric-friendly format
// Examples: "Control+n" -> "control_n", "F7" -> "f7", "Shift+a" -> "shift_a"
func normalizeKeyName(key string) string {
	normalized := strings.ToLower(key)
	normalized = strings.ReplaceAll(normalized, "+", "_")
	return normalized
}

// captureBaselineScreenshot captures and optionally saves the baseline screenshot
func (t Task) captureBaselineScreenshot(ctx context.Context, stream streamer.Connection, runIndex int) (image.Image, time.Duration, error) {
	cfg := t.conf.InteractionLatency

	start := time.Now()

	beforeImage, err := stream.ScrapeWebView(ctx, streamer.ScrapeViewRequest{
		SkipDomSelect:    false,
		DomElement:       "#remote-video",
		BakeDelay:        0,
		RTCStatsDur:      1 * time.Nanosecond,
		RTCStatsTickRate: 1 * time.Nanosecond,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("failed to capture baseline screenshot: %w", err)
	}

	captureTime := time.Since(start)

	// Save debug baseline if requested
	if cfg.SaveDebugScreenshots {
		body := bytes.NewBuffer(make([]byte, 0))
		if err := png.Encode(body, beforeImage); err == nil {
			outPath := filepath.Join(t.conf.OutputDir, fmt.Sprintf("interaction_debug_run%d_baseline.png", runIndex))
			if err := utils.WriteFileWorldReadable(outPath, body.Bytes()); err == nil {
				log.Debug(fmt.Sprintf("Saved debug baseline to %s", outPath))
			}
		}
	}

	return beforeImage, captureTime, nil
}

// sendKeyPressWithTiming sends a key press and measures the time taken
func (t Task) sendKeyPressWithTiming(ctx context.Context, stream streamer.Connection, key string) (time.Duration, error) {
	log.Notice(fmt.Sprintf("Pressing %s...", key))

	start := time.Now()
	err := stream.SendKeyPress(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("failed to send %s: %w", key, err)
	}

	duration := time.Since(start)
	log.Notice(fmt.Sprintf("%s sent in %.2f ms, detecting screen change...", key, duration.Seconds()*1000))

	return duration, nil
}

// processScreenshotSample processes a screenshot sample and checks for visual change
func (t Task) processScreenshotSample(
	sample screenshotSample,
	baselineImage image.Image,
	totalStart time.Time,
	runIndex int,
) (bool, float64, image.Image, error) {
	cfg := t.conf.InteractionLatency

	// Decode screenshot
	currentImage, err := png.Decode(bytes.NewBuffer(sample.screenshot))
	if err != nil {
		return false, 0, nil, fmt.Errorf("failed to decode screenshot: %w", err)
	}

	// Compare full images
	diff, err := imdiff.DiffImages(imdiff.ImageDiffRequest{
		A: baselineImage,
		B: currentImage,
	})
	if err != nil {
		return false, 0, nil, fmt.Errorf("failed to compare images: %w", err)
	}

	matchPct, _ := diff.MatchPct.Float64()
	changeDetected := matchPct < cfg.ChangeThreshold

	return changeDetected, matchPct, currentImage, nil
}

// saveDebugScreenshot saves a debug screenshot with run index
func (t Task) saveDebugScreenshot(img image.Image, runIndex, screenshotIndex int) {
	cfg := t.conf.InteractionLatency
	if !cfg.SaveDebugScreenshots {
		return
	}

	body := bytes.NewBuffer(make([]byte, 0))
	if err := png.Encode(body, img); err == nil {
		outPath := filepath.Join(t.conf.OutputDir, fmt.Sprintf("interaction_debug_run%d_%d.png", runIndex, screenshotIndex))
		if err := utils.WriteFileWorldReadable(outPath, body.Bytes()); err == nil {
			log.Debug(fmt.Sprintf("Saved debug screenshot to %s", outPath))
		}
	}
}

// recordInteractionMetrics records all interaction latency metrics as histograms
func (t Task) recordInteractionMetrics(ctx context.Context, result interactionTimingResult, keyName string) {
	// Record total measured latency
	totalLatencyHist := stats.NewHistogram("interaction_total_latency_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Total measured latency from key press to change detection (includes screenshot capture overhead)"))
	totalLatencyHist.Record(ctx, result.detectionTime.Seconds()*1000,
		stats.Attribute{Key: "key", Value: keyName})

	// Record net interaction latency
	netLatencyHist := stats.NewHistogram("interaction_net_latency_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Net interaction latency from key press to actual screen change (excludes screenshot capture overhead)"))
	netLatencyHist.Record(ctx, result.pureLatency.Seconds()*1000,
		stats.Attribute{Key: "key", Value: keyName})

	// Record screenshot capture duration
	screenshotCaptureHist := stats.NewHistogram("interaction_screenshot_capture_duration_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Time taken to capture the screenshot that detected the change"))
	screenshotCaptureHist.Record(ctx, result.captureDuration.Seconds()*1000,
		stats.Attribute{Key: "key", Value: keyName})

	// Record key press time
	keyPressHist := stats.NewHistogram("interaction_key_press_time_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Time taken to send keyboard event"))
	keyPressHist.Record(ctx, result.keyPressTime.Seconds()*1000,
		stats.Attribute{Key: "key", Value: keyName})

	// Record baseline capture time
	baselineCaptureHist := stats.NewHistogram("interaction_baseline_capture_time_ms",
		stats.WithUnits("ms"),
		stats.WithDescription("Time taken to capture baseline screenshot"))
	baselineCaptureHist.Record(ctx, result.baselineCaptureTime.Seconds()*1000,
		stats.Attribute{Key: "key", Value: keyName})

	// Record screenshot count
	screenshotCountHist := stats.NewHistogram("interaction_screenshot_count",
		stats.WithDescription("Number of screenshots captured until change detected"))
	screenshotCountHist.Record(ctx, float64(result.screenshotCount),
		stats.Attribute{Key: "key", Value: keyName})

	// Record similarity
	similarityHist := stats.NewHistogram("interaction_final_similarity",
		stats.WithDescription("Final image similarity when change was detected"))
	similarityHist.Record(ctx, result.similarity,
		stats.Attribute{Key: "key", Value: keyName})
}

// recordRunSummaryMetrics records summary metrics for the interaction test runs
func (t Task) recordRunSummaryMetrics(ctx context.Context, totalRuns, successfulRuns int, keyName string) {
	// Record total runs attempted
	totalRunsGauge := stats.NewGauge("interaction_total_runs",
		stats.WithDescription("Total number of interaction latency test runs attempted"))
	totalRunsGauge.Record(ctx, float64(totalRuns),
		stats.Attribute{Key: "key", Value: keyName})

	// Record successful runs
	successfulRunsGauge := stats.NewGauge("interaction_successful_runs",
		stats.WithDescription("Number of successful interaction latency test runs"))
	successfulRunsGauge.Record(ctx, float64(successfulRuns),
		stats.Attribute{Key: "key", Value: keyName})
}

// measureInteractionLatency measures E2E latency from user interaction to visual change
func (t Task) measureInteractionLatency(ctx context.Context, stream streamer.Connection, runIndex int, skipMetrics bool) error {
	cfg := t.conf.InteractionLatency
	// Get key press from configuration
	keyPress := cfg.KeyPress
	if keyPress == "" {
		keyPress = "F7" // Default fallback
	}
	normalizedKeyName := normalizeKeyName(keyPress)

	// Wait before starting the test (only for first run)
	if runIndex == 1 && cfg.DelayBeforeKeyPress > 0 {
		time.Sleep(cfg.DelayBeforeKeyPress)
	} else if runIndex > 1 {
		// Short delay between subsequent runs
		time.Sleep(1 * time.Second)
	}

	// Capture baseline screenshot
	baselineImage, baselineCaptureTime, err := t.captureBaselineScreenshot(ctx, stream, runIndex)
	if err != nil {
		return err
	}

	// Send key press and start timing
	totalStart := time.Now()
	keyPressTime, err := t.sendKeyPressWithTiming(ctx, stream, keyPress)
	if err != nil {
		return err
	}

	// Set up parallel screenshot capture
	samples := make(chan screenshotSample, 1000)
	ticker := time.NewTicker(16 * time.Millisecond)
	defer ticker.Stop()

	detectionCtx, cancel := context.WithTimeout(ctx, cfg.DetectionTimeout)
	defer cancel()

	wg := new(sync.WaitGroup)
	captureDone := make(chan struct{})
	screenshotIndex := 0
	const maxScreenshots = 100

	// Start parallel screenshot capture goroutine
	go func() {
		defer close(captureDone)
		for {
			select {
			case <-detectionCtx.Done():
				return
			case <-ticker.C:
				tickTime := time.Now()
				screenshotIndex++
				currentIndex := screenshotIndex
				wg.Add(1)

				go func(idx int, tickTime time.Time) {
					defer wg.Done()
					screenshot, err := stream.TakeScreenshot("#remote-video")
					captureCompleted := time.Now()

					samples <- screenshotSample{
						index:           idx,
						tickedAt:        tickTime,
						takenAt:         captureCompleted,
						captureDuration: captureCompleted.Sub(tickTime),
						screenshot:      screenshot,
						err:             err,
					}
				}(currentIndex, tickTime)
			}
		}
	}()

	finalizeCapture := func() {
		cancel()
		<-captureDone
		wg.Wait()
		close(samples)
	}

	// Process screenshots and detect change
	screenshotCount := 0
	var firstScreenshotIndex int
	firstScreenshotSaved := false

	for {
		select {
		case <-detectionCtx.Done():
			finalizeCapture()
			return fmt.Errorf("screen change not detected within timeout")

		case sample := <-samples:
			if sample.err != nil {
				continue
			}

			screenshotCount++

			if screenshotCount > maxScreenshots {
				finalizeCapture()
				return fmt.Errorf("screen change not detected within %d screenshots", maxScreenshots)
			}

			// Process screenshot and check for change
			changeDetected, similarity, currentImage, err := t.processScreenshotSample(sample, baselineImage, totalStart, runIndex)
			if err != nil {
				continue
			}

			// Save first screenshot for debugging
			if !firstScreenshotSaved && currentImage != nil {
				t.saveDebugScreenshot(currentImage, runIndex, sample.index)
				firstScreenshotIndex = sample.index
				firstScreenshotSaved = true
			}

			if changeDetected {
				finalizeCapture()

				// Save last screenshot only if it's different from the first
				if sample.index != firstScreenshotIndex {
					t.saveDebugScreenshot(currentImage, runIndex, sample.index)
				}

				detectionTime := sample.takenAt.Sub(totalStart)
				pureLatency := detectionTime - sample.captureDuration

				// Record metrics
				if !skipMetrics {
					t.recordInteractionMetrics(ctx, interactionTimingResult{
						baselineCaptureTime: baselineCaptureTime,
						keyPressTime:        keyPressTime,
						detectionTime:       detectionTime,
						pureLatency:         pureLatency,
						captureDuration:     sample.captureDuration,
						screenshotCount:     screenshotCount,
						similarity:          similarity,
						runIndex:            runIndex,
					}, normalizedKeyName)
				}

				return nil
			}
		}
	}
}

// measureBrowserFPS collects browser, kit, and RTC FPS measurements
func (t Task) measureBrowserFPS(ctx context.Context, stream streamer.Connection) error {
	cfg := t.conf.BrowserFPS

	// Wait before starting FPS measurement
	if cfg.DelayBeforeStart > 0 {
		log.Notice(fmt.Sprintf("Waiting %s before starting FPS measurement...", cfg.DelayBeforeStart))
		time.Sleep(cfg.DelayBeforeStart)
	}

	log.Notice(fmt.Sprintf("Starting FPS measurement for %s (collects Browser FPS, Kit FPS, and RTC FPS)...", cfg.CollectionDuration))

	_, err := stream.MeasureAverageFPS(ctx, streamer.MeasureAverageFPSRequest{
		Duration: cfg.CollectionDuration,
		Attributes: []stats.Attribute{
			{Key: "descriptor", Value: "performance_test"},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to measure FPS: %w", err)
	}

	log.Notice("FPS measurement completed (Browser FPS, Kit FPS, and RTC FPS collected)")
	return nil
}

// measureInteractionLatencyMultipleRuns runs interaction latency test multiple times and records metrics
func (t Task) measureInteractionLatencyMultipleRuns(ctx context.Context, stream streamer.Connection) error {
	cfg := t.conf.InteractionLatency

	// Get key press from configuration
	keyPress := cfg.KeyPress
	if keyPress == "" {
		keyPress = "F7"
	}
	normalizedKeyName := normalizeKeyName(keyPress)

	numRuns := cfg.NumRuns
	if numRuns < 1 {
		numRuns = 1
	}

	log.Notice(fmt.Sprintf("Starting interaction latency test with %d run(s) using key: %s", numRuns, keyPress))

	successfulRuns := 0
	totalRuns := numRuns

	for i := 1; i <= numRuns; i++ {
		log.Notice(fmt.Sprintf("=== Run %d/%d ===", i, numRuns))

		err := t.measureInteractionLatency(ctx, stream, i, false)
		if err != nil {
			log.Warn(fmt.Sprintf("Run %d/%d failed: %s", i, numRuns, err))
		} else {
			successfulRuns++
			log.Notice(fmt.Sprintf("Run %d/%d succeeded", i, numRuns))
		}
	}

	// Record summary metrics
	t.recordRunSummaryMetrics(ctx, totalRuns, successfulRuns, normalizedKeyName)

	log.Notice(fmt.Sprintf("Interaction latency test completed: %d/%d runs successful", successfulRuns, totalRuns))

	if successfulRuns == 0 {
		return fmt.Errorf("all %d runs failed", totalRuns)
	}

	return nil
}

// logRTCInboundVideoDims reads WebRTC stats and logs inbound video frame dimensions
func (t Task) logRTCInboundVideoDims(ctx context.Context, stream streamer.Connection) error {
	out, err := stream.EvaluateJS(ctx, `
		async (_) => {
			const statsArray = [];
			const report = await window.AppStreamer._stream._ragnarokApp.gridApp.h.g.getStats();
			report.forEach(stat => { statsArray.push(stat); });
			return statsArray;
		}
	`)
	if err != nil {
		return fmt.Errorf("failed to evaluate RTC stats: %w", err)
	}

	if w, h, ok := extractInboundVideoDims(out); ok {
		log.Notice(fmt.Sprintf("[StreamResolution] RTC inbound video dims: %dx%d", w, h))
	}
	return nil
}

// extractInboundVideoDims extracts frameWidth/frameHeight from inbound-rtp video stats
func extractInboundVideoDims(stats interface{}) (int, int, bool) {
	arr, ok := stats.([]any)
	if !ok {
		return 0, 0, false
	}
	for _, a := range arr {
		m, ok := a.(map[string]any)
		if !ok {
			continue
		}
		t, _ := m["type"].(string)
		if t != "inbound-rtp" {
			continue
		}
		kind, _ := m["kind"].(string)
		mediaType, _ := m["mediaType"].(string)
		if kind != "video" && mediaType != "video" {
			continue
		}
		wRaw, wOK := m["frameWidth"]
		hRaw, hOK := m["frameHeight"]
		if !wOK || !hOK {
			continue
		}
		w := toInt(wRaw)
		h := toInt(hRaw)
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

func toInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int32:
		return int(x)
	case int64:
		return int(x)
	default:
		return 0
	}
}
