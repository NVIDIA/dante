// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_kas

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"

	"github.com/nvidia/dante/src/dante/pkg/imdiff"
	"github.com/nvidia/dante/src/dante/pkg/kitwebexerciser"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/proxy"
	"github.com/nvidia/dante/src/dante/pkg/stats"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
	"github.com/nvidia/dante/src/dante/pkg/utils"
	"github.com/nvidia/dante/src/dante/pkg/uuid"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/validate_kas/types"
)

const (
	TaskName    = "validate-kas"
	Description = "Validate KAS by capturing stream frames"
)

type Task struct {
	workflowConf tasks.WorkflowConfig
	conf         types.Config
	clients      tasks.ClientConfig
}

func InitTask(conf tasks.WorkflowConfig) (task tasks.Task, err error) {
	t := Task{
		workflowConf: conf,
		conf:         conf.Tasks.ValidateKas,
		clients:      conf.Clients(),
	}
	return t, nil
}

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {

	if t.conf.Skip {
		log.Notice("OK: ValidateKAS skipped")
		return r, nil
	}

	log.Notice("Connecting to kit application stream...")
	tests, err := t.runStreamTests(r)
	tests = collectRequestIDs(tests, r)
	result := &types.Result{
		Tests: tests,
	}
	r.ValidateKas = result
	if err != nil {
		return r, fmt.Errorf("validate-kas failed: %w", err)
	}
	return r, nil
}

func collectRequestIDs(tests map[string]types.TestResult, r tasks.WorkflowResults) map[string]types.TestResult {
	var p *proxy.NVCFProxy
	p, ok := loadProxy(r)
	if !ok || p == nil {
		log.Warn("No NVCF Proxy found, skipping request ID collection")
		return tests
	}
	for sessionID, test := range tests {
		reqID, ok := p.GetReqID(sessionID)
		if ok {
			test.RequestID = reqID
		} else {
			log.Warn("No RequestID found for session", "sessionID", sessionID)
			continue
		}
		tests[sessionID] = test
	}
	return tests
}

func loadProxy(r tasks.WorkflowResults) (*proxy.NVCFProxy, bool) {
	if r.StartDanteProxy != nil && r.StartDanteProxy.Proxy != nil {
		p, ok := r.StartDanteProxy.Proxy.(*proxy.NVCFProxy)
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

func slimKitMediaParams(r tasks.WorkflowResults) map[string]string {
	if r.DeploySlimKitTask == nil || len(r.DeploySlimKitTask.NodePorts) == 0 {
		return nil
	}
	instance := r.DeploySlimKitTask.NodePorts[0]
	if instance.MediaPort == 0 {
		return nil
	}
	params := map[string]string{
		"mediaport": strconv.Itoa(instance.MediaPort),
	}
	if r.DeploySlimKitTask.NodeIP != "" {
		params["mediaserver"] = r.DeploySlimKitTask.NodeIP
	}
	return params
}

func proxyAddressParams(r tasks.WorkflowResults) map[string]string {
	p, ok := loadProxy(r)
	if !ok || p == nil {
		return nil
	}
	host := p.GetAddress()
	if host == "" {
		return nil
	}
	if host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	port := p.GetPort()
	if port <= 0 {
		return nil
	}
	return map[string]string{
		"signalingserver": host,
		"signalingport":   strconv.Itoa(port),
	}
}

func cookiesForValidate(conf types.Config, pageURL string) []streamer.Cookie {
	if len(conf.Cookies) == 0 {
		return nil
	}

	out := make([]streamer.Cookie, 0, len(conf.Cookies))
	for _, c := range conf.Cookies {
		if c.Name == "" {
			continue
		}
		path := c.Path
		if path == "" {
			path = "/"
		}
		out = append(out, streamer.Cookie{
			Name:  c.Name,
			Value: c.Value,
			Path:  path,
			URL:   pageURL,
		})
	}
	return out
}

func (t Task) GetName() string {
	return TaskName
}

func (t Task) runStreamTests(r tasks.WorkflowResults) (tests map[string]types.TestResult, err error) {
	ctx := stats.StartTrace("validate_kas",
		stats.WithDescription("Time to validate the kit application stream"),
		stats.WithTraceUnit("ms"))
	defer stats.StopTrace(ctx, stats.Attribute{})

	results := map[string]types.TestResult{}
	lastErr := error(nil)

	// Determine browsers to connect with; default to chromium if none specified
	browsers := cast(t.conf.FrameCapture.CaptureBrowsers)
	if len(browsers) == 0 {
		browsers = []streamer.Browser{"chromium"}
	}

	for _, browser := range browsers {
		// Use a stable dry-run session ID per browser to keep snapshots deterministic.
		sessionID := uuid.NewStringForKey(fmt.Sprintf("validate-kas:session:%s", browser))
		testResult := types.TestResult{
			SessionID: sessionID,
			RequestID: "",
			Success:   false,
		}

		additionalParams := proxyAddressParams(r)
		for k, v := range slimKitMediaParams(r) {
			if _, exists := additionalParams[k]; !exists {
				if additionalParams == nil {
					additionalParams = make(map[string]string)
				}
				additionalParams[k] = v
			}
		}
		page := streamer.GetLink(t.workflowConf, streamer.GetLinkRequest{
			MaxReconnects:    0,
			SessionID:        sessionID,
			AdditionalParams: additionalParams,
		})
		log.Info(fmt.Sprintf("Connecting to stream at '%s' (browser: %s, session: %s)", page, browser, sessionID))

		err := t.testBrowser(ctx, browser, page)
		if err != nil {
			log.Error(fmt.Sprintf("Browser %s test failed: %s", browser, err))
			lastErr = err
		} else {
			testResult.Success = true
			log.Notice(fmt.Sprintf("Browser %s test passed", browser))
		}

		results[sessionID] = testResult
	}
	return results, lastErr
}

func (t Task) testBrowser(ctx context.Context, browser streamer.Browser, page string) error {
	// Always connect to the stream
	stream, err := streamer.CreateStreamConnection(ctx, streamer.StreamConnectionRequest{
		URL:         page,
		Browser:     browser,
		PageWaitDur: t.conf.FrameCapture.CaptureDelay,
		SkipInstall: t.conf.FrameCapture.SkipInstall,
		ClientID:    t.conf.FrameCapture.ClientID,
		KitLogFile:  t.conf.FrameCapture.KitLogFile,
		Cookies:     cookiesForValidate(t.conf, page),
	})
	if err != nil {
		return fmt.Errorf("failed to connect to stream with browser %s: %w", browser, err)
	}
	defer stream.Close()

	// Frame capture + golden image comparison (optional)
	if t.conf.FrameCapture.CaptureFrame {
		if err := t.captureAndCompare(ctx, stream, browser); err != nil {
			return err
		}
	}

	// Latency measurement (optional)
	if t.conf.Latency.Measure {
		log.Notice("Measuring user input latency...")
		out, err := stream.MeasureInputLatency(ctx, streamer.MeasureInputLatencyRequest{
			Samples: t.conf.Latency.Samples,
		})
		if err != nil {
			return fmt.Errorf("failed to measure input latency: %w", err)
		}
		avgLatency := out.AverageLatency
		threshold := t.conf.Latency.Threshold
		if avgLatency > threshold {
			return fmt.Errorf("user input latency measure failed: %v > %v", avgLatency, threshold)
		}
		log.Notice(fmt.Sprintf("user input for %s passed: %v <= %v", browser, avgLatency, threshold))
	}

	// Debug commands (optional)
	for _, cmd := range t.conf.Debug.Commands {
		_, err := stream.ExecuteAndLogCommand(ctx, streamer.ExecuteAndLogCommandRequest{
			ShellCmd: cmd,
		})
		if err != nil {
			log.Error(fmt.Sprintf("failed to issue remote debug command: %s", err))
		}
	}

	// Run kitwebexerciser tests if configured
	if len(t.conf.TestSpecs) > 0 {
		log.Notice(fmt.Sprintf("Running %d kitwebexerciser test(s)...", len(t.conf.TestSpecs)))
		for i, spec := range t.conf.TestSpecs {
			if err := t.runKitTest(ctx, stream, spec, i); err != nil {
				return fmt.Errorf("kit test %d failed: %w", i+1, err)
			}
		}
	}

	return nil
}

// captureAndCompare captures a screenshot from the stream and optionally compares to a golden image.
func (t Task) captureAndCompare(ctx context.Context, stream streamer.Connection, browser streamer.Browser) error {
	log.Notice(fmt.Sprintf("Capturing frame from %s...", browser))

	im, err := stream.ScrapeWebView(ctx, streamer.ScrapeViewRequest{
		SceneURL:          t.conf.FrameCapture.SceneURL,
		CollectSceneStats: t.conf.FrameCapture.CollectSceneStats,
		StatsWaitDur:      t.conf.FrameCapture.CollectSceneStatsTimeout,
		BakeDelay:         t.conf.FrameCapture.BakeDelay,
		SkipDomSelect:     true,
	})
	if err != nil {
		return err
	}

	log.Notice(fmt.Sprintf("Reporting on screenshot for %s", browser))
	body := bytes.NewBuffer(make([]byte, 0))
	err = png.Encode(body, im)
	if err != nil {
		return err
	}

	err = utils.MkdirAllWorldReadable(t.conf.FrameCapture.OutputDir)
	if err != nil {
		return err
	}
	outPath := filepath.Join(t.conf.FrameCapture.OutputDir, fmt.Sprintf("%s_capture.png", browser))
	err = utils.WriteFileWorldReadable(outPath, body.Bytes())
	if err != nil {
		return err
	}

	if *t.conf.FrameCapture.CompareToGolden {
		err = t.compareToGolden(browser, im, outPath, t.conf.FrameCapture.GoldenPath, t.conf.FrameCapture.CompareTolerance, t.conf.FrameCapture.FreqCompareTolerance)
		if err != nil {
			return err
		}
	}

	return nil
}

// runKitTest runs a single kitwebexerciser test against the stream connection.
func (t Task) runKitTest(ctx context.Context, stream streamer.Connection, spec kitwebexerciser.TestSpec, testIndex int) error {
	log.Notice(fmt.Sprintf("Running kit test %d: %s", testIndex+1, spec.TestCase.Name))

	report, err := kitwebexerciser.RunTest(ctx, spec, stream)
	if err != nil {
		return fmt.Errorf("test execution failed: %w", err)
	}

	if !report.Success {
		return fmt.Errorf("test failed: %s", report.Error)
	}

	log.Notice(fmt.Sprintf("Kit test %d passed: %s (duration: %s)",
		testIndex+1, spec.TestCase.Name, report.Duration))

	return nil
}

func (t Task) compareToGolden(browser streamer.Browser, im image.Image, capturePath, goldenPath string, compareTolerance, freqTolerance float64) error {
	f, err := os.ReadFile(goldenPath)
	if err != nil {
		return fmt.Errorf("could not load golden image: %w", err)
	}
	golden, err := png.Decode(bytes.NewBuffer(f))
	if err != nil {
		return fmt.Errorf("could not decode golden image: %w", err)
	}

	diff, err := imdiff.DiffImages(imdiff.ImageDiffRequest{A: im, B: golden})
	if err != nil {
		return fmt.Errorf("could not compare golden image: %w", err)
	}
	pixelScore, _ := diff.MatchPct.Float64()

	freqDiff, err := imdiff.FreqDiffImages(imdiff.FreqDiffRequest{A: im, B: golden})
	if err != nil {
		return fmt.Errorf("could not freq-compare golden image: %w", err)
	}

	log.Notice(fmt.Sprintf("golden comparison for %s: pixel=%.4f (tol=%.2f) freq=%.4f (tol=%.2f)",
		browser, pixelScore, compareTolerance, freqDiff.SimilarityScore, freqTolerance))

	if pixelScore < compareTolerance {
		return fmt.Errorf("golden comparison failed (pixel): %.4f < %.2f\n%s",
			pixelScore, compareTolerance,
			imdiff.ImageReviewHint(capturePath, goldenPath, "compare_tolerance", pixelScore))
	}
	if freqDiff.SimilarityScore < freqTolerance {
		return fmt.Errorf("golden comparison failed (freq): %.4f < %.2f\n%s",
			freqDiff.SimilarityScore, freqTolerance,
			imdiff.ImageReviewHint(capturePath, goldenPath, "freq_compare_tolerance", freqDiff.SimilarityScore))
	}
	return nil
}

func cast(in []string) (out []streamer.Browser) {
	out = make([]streamer.Browser, len(in))
	for i := range in {
		out[i] = streamer.Browser(in[i])
	}
	return out
}
