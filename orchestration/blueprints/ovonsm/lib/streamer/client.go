// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package streamer provides a browser-based streaming client for testing Kit applications over WebRTC.
// It uses Playwright to automate browser interactions and measure performance metrics like FPS and latency.
package streamer

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/creasty/defaults"
	"github.com/mxschmitt/playwright-go"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/stats"
)

// Browser represents the browser type to use for streaming connections.
type Browser string

const (
	// BrowserChromium specifies the Chromium browser for streaming.
	BrowserChromium Browser = "chromium"
	// BrowserFirefox specifies the Firefox browser for streaming.
	BrowserFirefox Browser = "firefox"
)

const (
	// RunHeadless indicates whether to run browsers in headless mode.
	RunHeadless bool = true

	// ARPrefix is the prefix used for activity report console messages.
	ARPrefix string = "activity_report:"
	// ShellPrefix is the prefix used for shell command console messages.
	ShellPrefix string = "shell_execute_response:"
	// KitLogPrefix is the prefix used for kit log console messages.
	KitLogPrefix string = "kit_log_line:"
	// CommandMacroPrefix is the prefix used for command macro console messages.
	CommandMacroPrefix string = "command_macro_result:"
)

var (
	// KitFPSRe extracts FPS values from Kit application console messages.
	KitFPSRe = regexp.MustCompile(`fps:.*?"event_type":"fps".*?"fps":([0-9.]+)`)
	// RTCFPSRe extracts FPS values from WebRTC console messages.
	RTCFPSRe = regexp.MustCompile(`{codec: .*fps: ([0-9.]+),`)
	// CustomEventRe matches custom event messages from the stream (noise).
	CustomEventRe = regexp.MustCompile(`Custom (?:app )?message successfully (?:recieved|received) from stream\.`)
	// NullLogLineRe matches null/noise log lines that should be filtered out.
	NullLogLineRe = regexp.MustCompile(`"title":"unknown","status":100`)
	// FilterSpamRe filters spam console messages.
	FilterSpamRe = regexp.MustCompile(`Message successfully recieved from stream:`)
	// STUNNoResponseRe matches the console message for unanswered STUN checks (NVBug 5627131).
	STUNNoResponseRe = regexp.MustCompile(`(?i)sent STUN requests but did not receive any responses`)
	// SignInTimeoutRe matches the console message for a signaling sign-in timeout.
	SignInTimeoutRe = regexp.MustCompile(`(?i)sign[ _-]?in.{0,40}time(d[ _-]?out|out)`)
)

// Classified outcomes of a stream connection attempt.
const (
	outcomeSuccess        = "success"
	outcomeSignInTimeout  = "sign_in_timeout"
	outcomeStunNoResponse = "stun_no_response"
	outcomeICEFailed      = "ice_failed"
	outcomeOther          = "other"
)

// lastAttemptOutcome holds the classified outcome of the most recent stream
// connection attempt, so the task can propagate it into the run result.
var lastAttemptOutcome atomic.Value // string

// LastAttemptOutcome returns the classified outcome of the most recent stream
// connection attempt, or "" if no attempt has run yet (e.g. dry-run mode).
func LastAttemptOutcome() string {
	s, _ := lastAttemptOutcome.Load().(string)
	return s
}

// StreamConnectionRequest contains parameters for creating a stream connection.
type StreamConnectionRequest struct {
	Browser     Browser
	URL         string        `default:""`
	PageWaitDur time.Duration `default:"10s"`
	Cookies     []Cookie      `default:""`

	SkipInstall bool
	ClientID    int
	// If KitLogFile != ""
	// Then the streamer will attempt to smuggle logs out of the WebRTC data channel in JSON chunks.
	KitLogFile string `default:"" report:"true"`

	// Viewport size
	ViewportWidth  int `default:"1920"`
	ViewportHeight int `default:"1080"`
}

type Cookie struct {
	Name  string
	Value string
	Path  string
	URL   string
}

// EventHandler is a callback function for handling events from the browser.
type EventHandler func(eventType string, payload any)

// StreamReadyHandler is a callback function for when the stream is ready.
type StreamReadyHandler func()

// Connection defines the streamer client contract used by tasks.
// Real and mock implementations satisfy this interface.
type Connection interface {
	Close()
	Lock()
	Unlock()
	SetEventHandler(handler EventHandler)
	SetStreamReadyHandler(handler StreamReadyHandler)
	HasError() bool
	SimulateNetworkDisruption(ctx context.Context, req SimulateNetworkDisruptionRequest) error
	EvaluateJS(ctx context.Context, script string) (any, error)
	SendKeyPress(ctx context.Context, key string) error
	TakeScreenshot(domElement ...string) ([]byte, error)
	SetViewportSize(width, height int) error
	CheckFPSAvailability(ctx context.Context, waitDuration time.Duration) bool
	MeasureAverageFPS(ctx context.Context, req MeasureAverageFPSRequest) (MeasureAverageFPSResponse, error)
	ScrapeWebView(ctx context.Context, req ScrapeViewRequest) (image.Image, error)
	MeasureInputLatency(ctx context.Context, req MeasureInputLatencyRequest) (MeasureInputLatencyResponse, error)
	ExecuteMacro(ctx context.Context, req ExecuteMacroRequest) (ExecuteMacroResponse, error)
	ExecuteAndLogCommand(ctx context.Context, req ExecuteAndLogCommandRequest) (ExecuteAndLogCommandResponse, error)
}

func chromiumLaunchOptions(goarch string) playwright.BrowserTypeLaunchOptions {
	options := playwright.BrowserTypeLaunchOptions{
		Headless: playwright.Bool(RunHeadless),
	}
	if goarch != "arm64" {
		options.Channel = playwright.String("chrome-beta")
	}
	return options
}

// StreamConnection represents an active browser-based streaming session.
// It manages the browser instance, page interactions, and collects performance metrics.
type StreamConnection struct {
	req StreamConnectionRequest

	clientID int

	sceneReadyTrigger *sync.Cond
	sceneReady        bool

	shellResponseTrigger *sync.Cond
	shellResponses       chan shellResponse

	commandMacroResponseTrigger *sync.Cond
	commandMacroResponses       chan commandMacroResponse

	streamReadyBlocker     chan struct{}
	streamReadyBlockCloser *sync.Once

	// Stream error state - set when stream disconnects unexpectedly
	streamError     bool
	streamErrorOnce *sync.Once

	// FPS measurement state
	fpsMeasurementActive bool
	fpsMeasurementMutex  sync.RWMutex

	// Event handlers registered via ExposeFunction
	eventHandler       EventHandler
	streamReadyHandler StreamReadyHandler
	eventHandlerMutex  sync.RWMutex

	// Multi-part message reassembly buffer (keyed by message ID)
	multipartBuffer      map[string]*multipartMessage
	multipartBufferMutex sync.Mutex

	// Exclusive lock for test execution or other operations that need exclusive access
	exclusiveLock sync.Mutex

	pw      *playwright.Playwright
	browser playwright.Browser
	page    playwright.Page

	kitLogFile *os.File

	// Counter used to periodically sample ICE candidate-pair stats during streaming.
	streamStatsCount int

	// Failure signature seen in the client console (sign_in_timeout or
	// stun_no_response), stored once by OnConsole; first signature wins.
	attemptSignature atomic.Value // string
}

// CreateStreamConnection creates a new browser-based stream connection to the specified URL.
// It launches the browser, navigates to the URL, and waits for the stream to be ready.
func CreateStreamConnection(ctx context.Context, req StreamConnectionRequest) (Connection, error) {
	out := &StreamConnection{
		sceneReadyTrigger: sync.NewCond(new(sync.Mutex)),

		shellResponseTrigger: sync.NewCond(new(sync.Mutex)),
		shellResponses:       make(chan shellResponse, 100),

		commandMacroResponseTrigger: sync.NewCond(new(sync.Mutex)),
		commandMacroResponses:       make(chan commandMacroResponse, 100),

		streamReadyBlocker:     make(chan struct{}),
		streamReadyBlockCloser: new(sync.Once),

		streamErrorOnce: new(sync.Once),

		multipartBuffer: make(map[string]*multipartMessage),

		clientID: req.ClientID,
	}

	err := defaults.Set(&req)
	if err != nil {
		return nil, fmt.Errorf("could not update defaults: %w", err)
	}

	// Store the request for potential reconnection
	out.req = req

	if dante_exec.DefaultExecMode == "dry-run" {
		return newMockStreamConnection(req)
	}

	if !req.SkipInstall {
		err := playwright.Install()
		if err != nil {
			return nil, fmt.Errorf("could not install playwright tools: %w", err)
		}
	}

	connectStart := time.Now()
	failed := false
	defer func() {
		if failed {
			out.Close()
		}
	}()

	// Classified outcome of this attempt, consumed by the task (metric
	// attribute) and appended to the connection failure errors.
	attemptResult := outcomeOther
	defer func() {
		lastAttemptOutcome.Store(attemptResult)
	}()

	pw, err := playwright.Run()
	if err != nil {
		// If driver is missing, install once and retry (e.g. first run or after playwright-go upgrade).
		if req.SkipInstall && strings.Contains(err.Error(), "install the driver") {
			if installErr := playwright.Install(); installErr != nil {
				failed = true
				return nil, fmt.Errorf("could not install playwright tools: %w", installErr)
			}
			pw, err = playwright.Run()
		}
		if err != nil {
			failed = true
			return nil, fmt.Errorf("could not launch playwright: %w", err)
		}
	}
	out.pw = pw

	switch Browser(req.Browser) {
	case BrowserFirefox:
		out.browser, err = pw.Firefox.Launch(playwright.BrowserTypeLaunchOptions{
			Headless: playwright.Bool(RunHeadless),
		})
	case BrowserChromium:
		out.browser, err = pw.Chromium.Launch(chromiumLaunchOptions(runtime.GOARCH))
	default:
		failed = true
		return nil, fmt.Errorf("Browser not understood: %s", req.Browser)
	}
	if err != nil {
		failed = true
		return nil, fmt.Errorf("could not create browser: %w", err)
	}

	out.page, err = out.browser.NewPage(playwright.BrowserNewPageOptions{
		Viewport: &playwright.Size{
			Width:  req.ViewportWidth,
			Height: req.ViewportHeight,
		},
	})
	if err != nil {
		failed = true
		return nil, fmt.Errorf("could not create page: %w", err)
	}

	// Register DANTE event handlers via ExposeFunction
	// These allow the browser to call back into Go directly instead of using console.log
	if err := out.registerEventHandlers(); err != nil {
		failed = true
		return nil, fmt.Errorf("could not register event handlers: %w", err)
	}

	// Log all console messages from the browser (filtering out noise)
	out.page.OnConsole(func(m playwright.ConsoleMessage) {
		text := m.Text()
		// Track failure signatures for per-attempt outcome classification.
		if SignInTimeoutRe.MatchString(text) {
			out.attemptSignature.CompareAndSwap(nil, outcomeSignInTimeout)
		} else if STUNNoResponseRe.MatchString(text) {
			out.attemptSignature.CompareAndSwap(nil, outcomeStunNoResponse)
		}
		// Filter out noisy/spam messages
		if CustomEventRe.MatchString(text) || NullLogLineRe.MatchString(text) || FilterSpamRe.MatchString(text) {
			return
		}
		log.Debug("Console log: " + text)
	})

	// Initialize histograms once per connection (after OTLP provider is configured)
	initHistograms()

	for _, c := range req.Cookies {
		if err := out.SetCookie(c); err != nil {
			return nil, fmt.Errorf("could not set cookie %q before page load: %w", c.Name, err)
		}
	}

	trace := stats.StartTrace("stream_web_capture",
		stats.WithDescription("Time until web view frame appeared"),
		stats.WithTraceUnit("ms"))

	log.Debug("Visiting url", "url", req.URL)
	_, err = out.page.Goto(req.URL)
	if err != nil {
		return nil, fmt.Errorf("could not visit page: %w", err)
	}

	// Poll ICE candidate-pair stats every 2 s while waiting for the stream.
	// Runs entirely Go-side via page.Evaluate — no TypeScript changes needed.
	// Captures the bytes_sent/bytes_received trajectory so we can detect the
	// SBS/NAT drop pattern (sent>0, received=0) even before the connection
	// attempt concludes, without relying on internal Ragnarok field names in TS.
	stopICEPoll := make(chan struct{})
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopICEPoll:
				return
			case <-ticker.C:
				if state, err := out.getPeerConnectionState(); err == nil && state != nil {
					iceState, _ := state["iceConnectionState"].(string)
					if iceState == "" {
						continue
					}
					logArgs := []any{"ice_state", iceState}
					if pairs, err := out.getICECandidateStats(); err == nil {
						for _, p := range pairs {
							m, ok := p.(map[string]any)
							if !ok {
								continue
							}
							if nom, _ := m["nominated"].(bool); nom {
								sent, _ := toFloat64(m["bytesSent"])
								recv, _ := toFloat64(m["bytesReceived"])
								logArgs = append(logArgs, "bytes_sent", sent, "bytes_received", recv)
								if sent > 0 && recv == 0 && (iceState == "checking" || iceState == "failed") {
									log.Error("SBS drop pattern during prewarm poll",
										"ice_state", iceState, "bytes_sent", sent, "bytes_received", recv)
								}
								break
							}
						}
					}
					log.Debug("ICE prewarm poll", logArgs...)
				}
			}
		}
	}()

	log.Debug("Blocking until stream is ready...")
	select {
	case <-out.streamReadyBlocker:
	case <-time.After(req.PageWaitDur):
		close(stopICEPoll)
		timeoutICEState := ""
		if state, serr := out.getPeerConnectionState(); serr == nil && state != nil {
			timeoutICEState, _ = state["iceConnectionState"].(string)
		}
		attemptResult = out.classifyAttemptFailure(timeoutICEState)
		return nil, fmt.Errorf("stream never arrived in browser %s%s", req.Browser, outcomeSuffix(attemptResult))
	}
	close(stopICEPoll)

	// Check if stream disconnected during connection
	if out.streamError {
		// Capture WebRTC diagnostics to help triage ICE failures (e.g. NAT rule / eBPF
		// active_session race on NVCF Azure Colo clusters where :6004 drops packets).
		var iceState map[string]any
		var icePairs []any
		if state, err := out.getPeerConnectionState(); err == nil && state != nil {
			iceState = state
			log.Error("ICE state at stream failure",
				"iceConnectionState", state["iceConnectionState"],
				"peerConnectionState", state["peerConnectionState"],
				"iceGatheringState", state["iceGatheringState"],
			)
		}
		if pairs, err := out.getICECandidateStats(); err == nil && pairs != nil {
			icePairs = pairs
			log.Error("ICE candidate pair stats at stream failure", "candidatePairs", pairs)
		}
		failureICEState, _ := iceState["iceConnectionState"].(string)
		attemptResult = out.classifyAttemptFailure(failureICEState)
		recordICEConnectionMetrics(ctx, connectStart, "failure", iceState, icePairs)
		failed = true
		return nil, fmt.Errorf("stream disconnected unexpectedly during connection%s", outcomeSuffix(attemptResult))
	}

	// Emit success metrics: prewarm duration + ICE final state.
	if state, err := out.getPeerConnectionState(); err == nil {
		if pairs, err := out.getICECandidateStats(); err == nil {
			recordICEConnectionMetrics(ctx, connectStart, "success", state, pairs)
		}
	}

	stats.StopTrace(trace, stats.Attribute{Key: "success", Value: true})

	// After stream is ready, setup kit log smuggling if requested
	if req.KitLogFile != "" {
		err = out.startLogSmuggling(req.KitLogFile)
		if err != nil {
			failed = true
			return nil, fmt.Errorf("failed to start log smuggling: %w", err)
		}
	}

	attemptResult = outcomeSuccess
	return out, nil
}

// SimulateNetworkDisruptionRequest contains parameters for simulating network disruption.
type SimulateNetworkDisruptionRequest struct {
	DisconnectDuration time.Duration `default:"5s" helptext:"How long to simulate network disconnection" validate:"min=1ms"`
	ReconnectTimeout   time.Duration `default:"30s" helptext:"Maximum time to wait for automatic reconnection" validate:"min=1ms"`
}

// SimulateNetworkDisruption simulates a network disruption by going offline and then coming back online.
// This tests the automatic reconnection logic built into the streaming library.
func (c *StreamConnection) SimulateNetworkDisruption(ctx context.Context, req SimulateNetworkDisruptionRequest) error {
	err := defaults.Set(&req)
	if err != nil {
		return fmt.Errorf("could not set defaults: %w", err)
	}

	log.Notice("Simulating network disconnection...")

	// Get the browser context
	browserCtx := c.page.Context()
	if browserCtx == nil {
		return fmt.Errorf("browser context is nil")
	}

	// Set offline mode to simulate network disruption
	err = browserCtx.SetOffline(true)
	if err != nil {
		return fmt.Errorf("failed to set offline mode: %w", err)
	}
	// Ensure we always restore network connectivity, even if we return early due to context cancellation
	defer func() {
		if err := browserCtx.SetOffline(false); err != nil {
			log.Warn("Failed to restore network connectivity in defer", "error", err.Error())
		}
	}()

	log.Notice(fmt.Sprintf("Network disconnected. Waiting %v before reconnecting...", req.DisconnectDuration))

	// Wait for the specified disconnection duration
	select {
	case <-time.After(req.DisconnectDuration):
		// Continue
	case <-ctx.Done():
		return fmt.Errorf("context cancelled during disconnection: %w", ctx.Err())
	}

	// Network connectivity will be restored by the deferred SetOffline(false) call
	log.Notice("Restoring network connectivity...")

	// Wait for the stream to reconnect automatically
	log.Notice(fmt.Sprintf("Waiting for automatic reconnection (timeout: %v)...", req.ReconnectTimeout))
	return c.waitForReconnection(ctx, req.ReconnectTimeout)
}

// waitForReconnection waits for the stream to reconnect by checking the WebRTC peer connection state.
// This directly queries the underlying peer connection state which is more reliable than callbacks.
func (c *StreamConnection) waitForReconnection(ctx context.Context, timeout time.Duration) error {
	log.Debug("Starting reconnection detection via WebRTC peer connection state")

	// Give stream time to stabilize after coming back online
	time.Sleep(200 * time.Millisecond)

	// Poll for WebRTC peer connection state
	const pollInterval = 200 * time.Millisecond
	deadline := time.Now().Add(timeout)
	lastLogTime := time.Now()

	for {
		// Check if we've exceeded the timeout
		if time.Now().After(deadline) {
			// Get final diagnostic info before failing
			diagnostics, _ := c.getPeerConnectionState()
			log.Error("Stream did not reconnect within timeout", "timeout", timeout, "diagnostics", diagnostics)
			return fmt.Errorf("stream did not reconnect within %v", timeout)
		}

		// Check context cancellation
		select {
		case <-ctx.Done():
			return fmt.Errorf("context cancelled while waiting for reconnection: %w", ctx.Err())
		default:
		}

		// Query the WebRTC peer connection state directly
		result, err := c.getPeerConnectionState()
		if err != nil {
			log.Debug("Failed to query WebRTC peer connection state", "error", err.Error())
			time.Sleep(pollInterval)
			continue
		}

		// Log status periodically (every 2 seconds)
		if time.Since(lastLogTime) > 2*time.Second {
			log.Info("Waiting for reconnection", "peer_connection_state", result)
			lastLogTime = time.Now()
		}

		// Check WebRTC peer connection state
		peerState, hasPeerState := result["peerConnectionState"].(string)
		iceState, hasIceState := result["iceConnectionState"].(string)

		if hasPeerState && hasIceState {
			log.Debug("Peer connection state", "peerConnectionState", peerState, "iceConnectionState", iceState)

			// Connection is established when both peer connection and ICE connection are in connected state
			if peerState == "connected" && (iceState == "connected" || iceState == "completed") {
				log.Notice("Stream reconnected (WebRTC peer connection state is connected)")
				return nil
			}
		}

		time.Sleep(pollInterval)
	}
}

// getPeerConnectionState retrieves the WebRTC peer connection state from the browser.
// It returns a map containing connection state information that can be inspected in Go.
//
// NOTE — internal Ragnarok library path:
//
//	window.AppStreamer._stream._ragnarokApp._streamClient.rc.pc
//
// AppStreamer is the public API surface of @nvidia/omniverse-webrtc-streaming-library.
// _stream, _ragnarokApp, _streamClient are internal fields — prefixed with "_" to signal
// they are private and may change between library versions. "rc" is believed to be the
// RagnarokClient instance (the name may be minified in production builds); "pc" is the
// underlying RTCPeerConnection. This path was already present in the Dante codebase and
// is used as a best-effort diagnostic read — if the library restructures its internals
// this code silently returns nil/error rather than crashing, so it is safe to call.
func (c *StreamConnection) getPeerConnectionState() (map[string]any, error) {
	result, err := c.page.Evaluate(`
		(_) => {
			if (window.AppStreamer && window.AppStreamer._stream) {
				try {
					const stream = window.AppStreamer._stream;
					if (stream._ragnarokApp && stream._ragnarokApp._streamClient) {
						// rc = RagnarokClient (may be minified); pc = RTCPeerConnection
						const peerConnection = stream._ragnarokApp._streamClient.rc?.pc;
						if (peerConnection) {
							// Return the entire peer connection state as an object
							return {
								peerConnectionState: peerConnection.connectionState,
								iceConnectionState: peerConnection.iceConnectionState,
								iceGatheringState: peerConnection.iceGatheringState,
								signalingState: peerConnection.signalingState,
								hasStream: true
							};
						}
					}
				} catch (e) {
					return { error: e.message, hasStream: true };
				}
			}
			return { hasStream: false };
		}
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate peer connection state: %w", err)
	}

	// Convert the result to a map
	statusMap, ok := result.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected result type: %T", result)
	}

	return statusMap, nil
}

// recordICEConnectionMetrics emits OTEL metrics for every prewarm connection attempt,
// success or failure. All logic lives here; the TypeScript layer emits raw events.
//
// Signals recorded:
//  1. stream_prewarm_duration_ms (histogram, labels: result, ice_state)
//     Time from connect start to resolution. Enables p50/p99 per outcome.
//  2. stream_connection_result (counter, labels: result, ice_state)
//     result = "success" | "failure". ice_state = "checking" | "failed" |
//     "disconnected" | "unknown" | "connected" (success case).
//  3. stream_ice_bytes_sent / stream_ice_bytes_received (gauges, label: ice_state)
//     Bytes on the nominated candidate pair. sent>0 with received=0 is the
//     smoking gun for the SBS/NAT drop pattern (NVBug 6235861).
func recordICEConnectionMetrics(ctx context.Context, connectStart time.Time, result string, state map[string]any, pairs []any) {
	elapsedMs := float64(time.Since(connectStart).Milliseconds())

	iceState := "unknown"
	if state != nil {
		if s, ok := state["iceConnectionState"].(string); ok && s != "" {
			switch s {
			case "checking", "failed", "disconnected", "connected", "completed":
				iceState = s
			}
		}
	}

	resultAttr := stats.Attribute{Key: "result", Value: result}
	stateAttr := stats.Attribute{Key: "ice_state", Value: iceState}

	// 1. Duration histogram.
	dur := stats.NewHistogram("stream_prewarm_duration_ms",
		stats.WithDescription("Prewarm connection duration by result and ICE state"))
	dur.Record(ctx, elapsedMs, resultAttr, stateAttr)

	// 2. Result counter.
	rc := stats.NewCounter("stream_connection_result",
		stats.WithDescription("WebRTC prewarm outcomes by result and ICE state"))
	rc.Record(ctx, 1, resultAttr, stateAttr)

	// 3. Bytes on nominated candidate pair.
	if pairs != nil {
		var bytesSent, bytesReceived float64
		for _, p := range pairs {
			m, ok := p.(map[string]any)
			if !ok {
				continue
			}
			nominated, _ := m["nominated"].(bool)
			if !nominated {
				continue
			}
			if v, ok := toFloat64(m["bytesSent"]); ok {
				bytesSent = v
			}
			if v, ok := toFloat64(m["bytesReceived"]); ok {
				bytesReceived = v
			}
			break
		}
		sent := stats.NewGauge("stream_ice_bytes_sent",
			stats.WithDescription("Bytes sent on nominated ICE candidate pair"))
		sent.Record(ctx, bytesSent, resultAttr, stateAttr)
		recv := stats.NewGauge("stream_ice_bytes_received",
			stats.WithDescription("Bytes received on nominated ICE candidate pair"))
		recv.Record(ctx, bytesReceived, resultAttr, stateAttr)

		if result == "failure" && bytesSent > 0 && bytesReceived == 0 {
			log.Error("SBS drop pattern: packets leaving client but none received",
				"ice_state", iceState,
				"bytes_sent", bytesSent,
				"bytes_received", bytesReceived,
			)
		}
	}
}

// getICECandidateStats retrieves WebRTC candidate-pair stats from the browser.
// Returns the candidate pairs, local candidates, and remote candidates at the
// moment of call. Useful for diagnosing ICE failures: a pair with bytesSent>0
// and bytesReceived=0 indicates packets are leaving the client but being dropped
// on the remote side (e.g. eBPF XDP drop on port 6004).
func (c *StreamConnection) getICECandidateStats() ([]any, error) {
	result, err := c.page.Evaluate(`
		async (_) => {
			try {
				// rc = RagnarokClient (may be minified); pc = RTCPeerConnection.
				// See getPeerConnectionState for a full explanation of this path.
				const pc = window.AppStreamer?._stream?._ragnarokApp?._streamClient?.rc?.pc;
				if (!pc) return null;
				const report = await pc.getStats();
				const out = [];
				report.forEach(s => {
					if (s.type === 'candidate-pair' || s.type === 'local-candidate' || s.type === 'remote-candidate') {
						out.push({
							type:          s.type,
							id:            s.id,
							state:         s.state,
							nominated:     s.nominated,
							// STUN checks sent/answered (NVBug 5627131)
							requestsSent:      s.requestsSent,
							responsesReceived: s.responsesReceived,
							bytesSent:     s.bytesSent,
							bytesReceived: s.bytesReceived,
							// local-candidate / remote-candidate fields
							address:       s.address,
							ip:            s.ip,
							port:          s.port,
							protocol:      s.protocol,
							candidateType: s.candidateType,
						});
					}
				});
				return out;
			} catch(e) {
				return null;
			}
		}
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to evaluate ICE candidate stats: %w", err)
	}
	if result == nil {
		return nil, nil
	}
	pairs, ok := result.([]any)
	if !ok {
		return nil, fmt.Errorf("unexpected result type: %T", result)
	}
	return pairs, nil
}

// outcomeSuffix renders a classified outcome as an error-message suffix
// (": stun_no_response"), empty for the unclassified case.
func outcomeSuffix(o string) string {
	if o == outcomeOther {
		return ""
	}
	return ": " + o
}

// classifyAttemptFailure maps the signals collected during a failed connection
// attempt to a coarse outcome class.
func (c *StreamConnection) classifyAttemptFailure(iceState string) string {
	if sig, ok := c.attemptSignature.Load().(string); ok {
		return sig
	}
	if iceState == "failed" {
		return outcomeICEFailed
	}
	return outcomeOther
}

// Close cleans up the stream connection by closing the browser and Playwright instance.
func (c *StreamConnection) startLogSmuggling(kitLogFile string) error {
	// Create parent directory if it doesn't exist
	dir := filepath.Dir(kitLogFile)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("failed to create kit log directory: %w", err)
	}

	f, err := os.OpenFile(kitLogFile, os.O_CREATE|os.O_WRONLY, 0666)
	if err != nil {
		return fmt.Errorf("failed to open kit log output file: %w", err)
	}
	c.kitLogFile = f

	log.Info("Starting kit log smuggling", "file", kitLogFile)
	err = c.beginLogSmuggling()
	if err != nil {
		return fmt.Errorf("failed to begin log smuggling: %w", err)
	}
	return nil
}

func (c *StreamConnection) beginLogSmuggling() error {
	_, err := c.page.Evaluate(
		fmt.Sprintf(`
			(_) => {
				window.sendMessageToKitAppWithID("begin_log_smuggling", {}, %d)
			}
		`, c.clientID),
	)
	if err != nil {
		return fmt.Errorf("failed to send begin_log_smuggling request: %w", err)
	}
	log.Info("Sent begin_log_smuggling request to Kit app")
	return nil
}

func (c *StreamConnection) Close() {
	if c.kitLogFile != nil {
		err := c.kitLogFile.Close()
		if err != nil {
			log.Warn("Could not close kit log file", "error", err.Error())
		}
	}
	if c.browser != nil {
		err := c.browser.Close()
		if err != nil {
			log.Warn(fmt.Sprintf("Could not close browser: %s", err.Error()))
		}
	}
	if c.pw != nil {
		err := c.pw.Stop()
		if err != nil {
			log.Warn(fmt.Sprintf("Could not close playwright: %s", err.Error()))
		}
	}
}

// SetEventHandler sets the callback for handling events from the browser.
// The handler will be called when the browser calls window.DANTE_HandleEvent(eventType, payload).
func (c *StreamConnection) SetEventHandler(handler EventHandler) {
	c.eventHandlerMutex.Lock()
	defer c.eventHandlerMutex.Unlock()
	c.eventHandler = handler
}

// SetStreamReadyHandler sets the callback for when the stream is ready.
// The handler will be called when the browser calls window.DANTE_StreamReady().
func (c *StreamConnection) SetStreamReadyHandler(handler StreamReadyHandler) {
	c.eventHandlerMutex.Lock()
	defer c.eventHandlerMutex.Unlock()
	c.streamReadyHandler = handler
}

// HasError returns true if the stream encountered an error (e.g., disconnected unexpectedly).
func (c *StreamConnection) HasError() bool {
	return c.streamError
}

// Lock acquires exclusive access to the stream connection.
// Use this when performing operations that require exclusive control (e.g., running tests).
func (c *StreamConnection) Lock() {
	c.exclusiveLock.Lock()
}

// Unlock releases exclusive access to the stream connection.
func (c *StreamConnection) Unlock() {
	c.exclusiveLock.Unlock()
}

// registerEventHandlers exposes Go functions to the browser via Playwright's ExposeFunction.
// This allows the browser JavaScript to call back into Go directly.
func (c *StreamConnection) registerEventHandlers() error {
	// Expose DANTE_HandleEvent function to the browser
	err := c.page.ExposeFunction("DANTE_HandleEvent", func(args ...any) any {
		if len(args) < 2 {
			log.Warn("DANTE_HandleEvent called with insufficient arguments", "args", args)
			return nil
		}

		eventType, ok := args[0].(string)
		if !ok {
			log.Warn("DANTE_HandleEvent: eventType is not a string", "type", fmt.Sprintf("%T", args[0]))
			return nil
		}

		payload := args[1]

		// Dispatch event to appropriate handler based on event type
		c.dispatchEvent(eventType, payload)

		// Also call custom handler if set
		c.eventHandlerMutex.RLock()
		handler := c.eventHandler
		c.eventHandlerMutex.RUnlock()

		if handler != nil {
			handler(eventType, payload)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to expose DANTE_HandleEvent: %w", err)
	}

	log.Info("Registered DANTE event handlers via ExposeFunction")
	return nil
}

// dispatchEvent handles events received from the browser via DANTE_HandleEvent.
// This handles events received from the browser via DANTE_HandleEvent.
func (c *StreamConnection) dispatchEvent(eventType string, payload any) {
	// Initialize histograms if not already done
	initHistograms()

	switch eventType {
	case "activity_report":
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Warn("Failed to marshal activity report payload", "error", err.Error())
			return
		}
		if err := importStats(context.Background(), payloadBytes); err != nil {
			log.Warn("Failed to import activity report stats", "error", err.Error())
		}

	case "shell_execute_response":
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Warn("Failed to marshal shell response payload", "error", err.Error())
			return
		}
		c.shellResponseTrigger.L.Lock()
		c.shellResponses <- parseShellResponse(string(payloadBytes))
		c.shellResponseTrigger.Broadcast()
		c.shellResponseTrigger.L.Unlock()

	case "command_macro_result":
		log.Info("Command macro result received via DANTE bridge!")

		// Handle multi-part messages from the stream SDK
		if reassembled, isMultipart := c.reassembleMultipart(eventType, payload); isMultipart {
			if reassembled == "" {
				// Still waiting for more parts
				return
			}
			// All parts received — parse the reassembled payload string
			log.Info("[COMMAND_MACRO] Processing reassembled multi-part message")
			c.commandMacroResponseTrigger.L.Lock()
			c.commandMacroResponses <- parseCommandMacroResponse(reassembled)
			c.commandMacroResponseTrigger.Broadcast()
			c.commandMacroResponseTrigger.L.Unlock()
			return
		}

		// Single-part message — process normally
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			log.Warn("Failed to marshal command macro payload", "error", err.Error())
			return
		}
		c.commandMacroResponseTrigger.L.Lock()
		c.commandMacroResponses <- parseCommandMacroResponse(string(payloadBytes))
		c.commandMacroResponseTrigger.Broadcast()
		c.commandMacroResponseTrigger.L.Unlock()

	case "kit_log_line":
		if c.kitLogFile != nil {
			// Extract line from payload - may be nested in payload.payload
			payloadMap := c.extractPayloadMap(payload)
			if payloadMap == nil {
				log.Warn("kit_log_line payload could not be parsed", "type", fmt.Sprintf("%T", payload), "payload", payload)
				return
			}
			// Check for nested payload structure
			if nestedPayload, ok := payloadMap["payload"].(map[string]any); ok {
				payloadMap = nestedPayload
			}
			line, ok := payloadMap["line"].(string)
			if !ok {
				log.Warn("kit_log_line payload missing 'line' field", "payload", payloadMap)
				return
			}
			if _, err := c.kitLogFile.WriteString(line + "\n"); err != nil {
				log.Warn("Failed to write kit log line to file", "error", err.Error())
			}
		}

	case "load_event":
		payloadMap := c.extractPayloadMap(payload)
		if payloadMap == nil {
			log.Warn("load_event payload could not be parsed", "type", fmt.Sprintf("%T", payload), "payload", payload)
			return
		}
		c.handleLoadEvent(payloadMap)

	case "fps":
		if !c.IsFPSMeasurementActive() {
			return
		}
		payloadMap := c.extractPayloadMap(payload)
		if payloadMap == nil {
			log.Warn("fps payload could not be parsed", "type", fmt.Sprintf("%T", payload))
			return
		}

		// Check if fps is nested inside a "payload" field
		var fpsVal float64
		var ok bool
		if nestedPayload, hasNested := payloadMap["payload"].(map[string]any); hasNested {
			fpsVal, ok = nestedPayload["fps"].(float64)
		} else {
			fpsVal, ok = payloadMap["fps"].(float64)
		}

		if ok {
			streamKitFPSHistogram.Record(context.Background(), fpsVal)
		}

	case "stream_start":
		// Check status in payload - only signal ready on success
		payloadMap := c.extractPayloadMap(payload)
		if payloadMap == nil {
			log.Warn("stream_start payload could not be parsed", "type", fmt.Sprintf("%T", payload))
			return
		}

		status, _ := payloadMap["status"].(string)
		log.Notice("Stream start event received", "status", status)

		if status == "success" {
			log.Notice("Stream started successfully - signaling ready")
			c.streamReadyBlockCloser.Do(func() { close(c.streamReadyBlocker) })

			// Call stream ready handler if set
			c.eventHandlerMutex.RLock()
			handler := c.streamReadyHandler
			c.eventHandlerMutex.RUnlock()
			if handler != nil {
				handler()
			}
		} else if status == "warning" {
			log.Warn("Stream started with warning", "payload", payload)
		} else if status == "error" {
			log.Error("Stream start failed", "payload", payload)
		}

	case "stream_warning":
		log.Warn("Stream warning received", "payload", payload)

	case "stream_error":
		log.Error("Stream error received", "payload", payload)

	case "stream_stats":
		payloadMap := c.extractPayloadMap(payload)
		if payloadMap == nil {
			log.Warn("stream_stats payload could not be parsed", "type", fmt.Sprintf("%T", payload))
			return
		}
		c.recordStreamStats(payloadMap)

	case "stream_update":
		log.Debug("Stream update event received", "payload", payload)

	case "stream_stop", "stream_terminate":
		log.Error("Stream stopped/terminated", "type", eventType, "payload", payload)
		c.streamErrorOnce.Do(func() {
			c.streamError = true
			// Signal stream ready to unblock any waiters
			c.streamReadyBlockCloser.Do(func() { close(c.streamReadyBlocker) })
		})

	default:
		log.Debug("Unhandled DANTE event", "type", eventType, "payload", payload)
	}
}

// extractPayloadMap attempts to convert a payload to a map.
// It handles both map[string]any and JSON string payloads.
func (c *StreamConnection) extractPayloadMap(payload any) map[string]any {
	// If it's already a map, return it
	if payloadMap, ok := payload.(map[string]any); ok {
		return payloadMap
	}

	// If it's a string, try to unmarshal it as JSON
	if payloadStr, ok := payload.(string); ok {
		var payloadMap map[string]any
		if err := json.Unmarshal([]byte(payloadStr), &payloadMap); err != nil {
			log.Debug("Failed to unmarshal payload string as JSON", "error", err.Error(), "payload", payloadStr)
			return nil
		}
		return payloadMap
	}

	return nil
}

// streamStatsHistograms caches histograms for stream stats to avoid recreating them.
var (
	streamStatsHistograms     = make(map[string]stats.Histogram)
	streamStatsHistogramMutex sync.RWMutex
)

// getOrCreateStreamStatHistogram gets or creates a histogram for a stream stat field.
func getOrCreateStreamStatHistogram(fieldName string) stats.Histogram {
	streamStatsHistogramMutex.RLock()
	h, ok := streamStatsHistograms[fieldName]
	streamStatsHistogramMutex.RUnlock()

	if ok {
		return h
	}

	streamStatsHistogramMutex.Lock()
	defer streamStatsHistogramMutex.Unlock()

	// Double-check after acquiring write lock
	if h, ok := streamStatsHistograms[fieldName]; ok {
		return h
	}

	// Create new histogram for this field
	h = stats.NewHistogram(
		fmt.Sprintf("stream_stat_%s", fieldName),
		stats.WithDescription(fmt.Sprintf("Stream statistic: %s", fieldName)),
	)
	streamStatsHistograms[fieldName] = h
	return h
}

// recordStreamStats records stream statistics as histogram samples.
// Every 10 samples it also logs a snapshot of the active ICE candidate-pair
// bytes sent/received. A pair with bytesSent>0 and bytesReceived=0 indicates
// packets are leaving the client but being dropped on the remote side (e.g.
// eBPF XDP drop or stale iptables rule on the RP VM).
func (c *StreamConnection) recordStreamStats(payload map[string]any) {
	for fieldName, value := range payload {
		var floatVal float64
		switch v := value.(type) {
		case float64:
			floatVal = v
		case int:
			floatVal = float64(v)
		case int64:
			floatVal = float64(v)
		default:
			// Skip non-numeric fields (like codec string)
			continue
		}

		// Use specific histogram name for fps to match legacy metric name
		if fieldName == "fps" {
			streamBrowserFPSHistogram.Record(context.Background(), floatVal)
		} else {
			h := getOrCreateStreamStatHistogram(fieldName)
			h.Record(context.Background(), floatVal)
		}
	}

	c.streamStatsCount++
	if c.streamStatsCount%10 == 0 && c.page != nil {
		if pairs, err := c.getICECandidateStats(); err == nil && pairs != nil {
			log.Debug("ICE candidate pair stats (periodic)", "sample", c.streamStatsCount, "candidatePairs", pairs)
		}
	}
}

// handleLoadEvent processes load events from the browser.
func (c *StreamConnection) handleLoadEvent(payload map[string]any) {
	// The payload may have nested structure: {event_type, payload: {event_type, time, description}}
	// Check if there's a nested "payload" field and use that instead
	actualPayload := payload
	if nestedPayload, ok := payload["payload"].(map[string]any); ok {
		actualPayload = nestedPayload
	}

	// NOTE: Not deleted the log line here since perf test will use it for tracking event timestamp
	log.Info("Load event received", "payload", actualPayload)

	// Extract event type and time from payload
	kitEventType, _ := actualPayload["event_type"].(string)
	description, _ := actualPayload["description"].(string)
	timeVal, ok := actualPayload["time"].(float64)
	if !ok {
		log.Warn("load_event missing 'time' field", "payload", payload)
		return
	}

	log.Info("Load event received", "event_type", kitEventType, "time", timeVal, "description", description)

	attrs := []stats.Attribute{
		{Key: "description", Value: description},
		{Key: "kit_event_type", Value: kitEventType},
	}

	switch kitEventType {
	case "omni.usd.StageEventType.OPENING":
		loadEventOpeningTimeHistogram.Record(context.Background(), timeVal, attrs...)
	case "omni.usd.StageEventType.OPENED":
		loadEventOpenedTimeHistogram.Record(context.Background(), timeVal, attrs...)
	case "omni.usd.StageEventType.ASSETS_LOADED":
		loadEventLoadedTimeHistogram.Record(context.Background(), timeVal, attrs...)
		// Signal scene ready and start FPS measurement on ASSETS_LOADED
		c.sceneReadyTrigger.L.Lock()
		c.sceneReady = true
		c.sceneReadyTrigger.Broadcast()
		c.sceneReadyTrigger.L.Unlock()
		c.StartFPSMeasurement()
	case "omni.usd.StageEventType.NEW_FRAME":
		loadEventNewFrameTimeHistogram.Record(context.Background(), timeVal, attrs...)
	default:
		log.Warn("Unhandled load event type", "type", kitEventType)
	}
}

// StartFPSMeasurement begins collecting FPS measurements
func (c *StreamConnection) StartFPSMeasurement() {
	c.fpsMeasurementMutex.Lock()
	defer c.fpsMeasurementMutex.Unlock()

	if c.fpsMeasurementActive {
		return
	}

	c.fpsMeasurementActive = true
	log.Info("Started FPS measurement collection")
}

// StopFPSMeasurement stops collecting FPS measurements
func (c *StreamConnection) StopFPSMeasurement() {
	c.fpsMeasurementMutex.Lock()
	defer c.fpsMeasurementMutex.Unlock()

	if !c.fpsMeasurementActive {
		log.Warn("FPS measurement is not currently active")
		return
	}

	c.fpsMeasurementActive = false
	log.Info("Stopped FPS measurement collection")
}

// IsFPSMeasurementActive returns whether FPS measurement is currently active
func (c *StreamConnection) IsFPSMeasurementActive() bool {
	c.fpsMeasurementMutex.RLock()
	defer c.fpsMeasurementMutex.RUnlock()
	return c.fpsMeasurementActive
}

var (
	fpsBuckets []float64 = []float64{
		10,
		20,
		30,
		40,
		50,
		60,
		70,
	}

	// Histograms are lazily initialized to ensure they use the correct OTLP-configured provider
	streamKitFPSHistogram          stats.Histogram
	streamBrowserFPSHistogram      stats.Histogram
	measureAverageKitFPSHist       stats.Histogram
	measureAverageRTCFPSHist       stats.Histogram
	loadEventOpeningTimeHistogram  stats.Histogram
	loadEventOpenedTimeHistogram   stats.Histogram
	loadEventLoadedTimeHistogram   stats.Histogram
	loadEventNewFrameTimeHistogram stats.Histogram

	histogramsOnce sync.Once
)

// initHistograms lazily initializes histogram metrics on first use.
// This ensures histograms are created after the stats provider is configured with OTLP settings.
func initHistograms() {
	histogramsOnce.Do(func() {
		streamKitFPSHistogram = stats.NewHistogram("stream_kit_reported_fps", stats.WithUnits("fps"), stats.WithDescription("The FPS reportedly generated by the kit application at the end of the stream"), stats.WithBuckets(fpsBuckets))
		streamBrowserFPSHistogram = stats.NewHistogram("stream_browser_reported_fps", stats.WithUnits("fps"), stats.WithDescription("The FPS reportedly generated by Ragnarok client"), stats.WithBuckets(fpsBuckets))
		measureAverageKitFPSHist = stats.NewHistogram("measure_average_kit_fps", stats.WithUnits("fps"), stats.WithDescription("Kit FPS samples"), stats.WithBuckets(fpsBuckets))
		measureAverageRTCFPSHist = stats.NewHistogram("measure_average_rtc_fps", stats.WithUnits("fps"), stats.WithDescription("RTC FPS samples"), stats.WithBuckets(fpsBuckets))
		loadEventOpeningTimeHistogram = stats.NewHistogram("load_event_opening_time", stats.WithUnits("s"), stats.WithDescription("Kit load event opening times (seconds)"))
		loadEventOpenedTimeHistogram = stats.NewHistogram("load_event_opened_time", stats.WithUnits("s"), stats.WithDescription("Kit load event opened times (seconds)"))
		loadEventLoadedTimeHistogram = stats.NewHistogram("load_event_loaded_time", stats.WithUnits("s"), stats.WithDescription("Kit load event assets loaded times (seconds)"))
		loadEventNewFrameTimeHistogram = stats.NewHistogram("load_event_new_frame_time", stats.WithUnits("s"), stats.WithDescription("Kit load event new frame times (seconds)"))
	})
}

// waitOnCond waits on a condition variable until the condition is met or the context is cancelled.
// Based on https://pkg.go.dev/context#AfterFunc example
func waitOnCond(ctx context.Context, cond *sync.Cond, conditionMet func() bool) error {
	stopf := context.AfterFunc(ctx, func() {
		cond.L.Lock()
		defer cond.L.Unlock()

		cond.Broadcast()
	})
	defer stopf()

	for !conditionMet() {
		cond.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}

	return nil
}

// waitForStats waits for the scene to be ready (ASSETS_LOADED event).
// Stats are now parsed directly into histograms when activity_report arrives.
func (c *StreamConnection) waitForStats(ctx context.Context, waitDur time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, waitDur)
	defer cancel()

	c.sceneReadyTrigger.L.Lock()
	defer c.sceneReadyTrigger.L.Unlock()

	err := waitOnCond(ctx, c.sceneReadyTrigger, func() bool { return c.sceneReady })
	if err != nil {
		return fmt.Errorf("scene did not become ready: %w", err)
	}
	return nil
}

// importStats parses and imports scene loading statistics into histograms.
func importStats(ctx context.Context, raw []byte) error {
	agg := map[string][]stat{}
	m := CustomEvent[SceneStats]{}
	err := json.Unmarshal(raw, &m)
	if err != nil {
		return fmt.Errorf("could not unmarshal scene stats: %w", err)
	}

	nodes := []dfsNode{}
	for _, n := range m.Payload.USD.Read.HTTPS {
		nodes = append(nodes, dfsNode{
			m:    n,
			path: []string{},
		})
	}

	for len(nodes) > 0 {
		n := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		for k, v := range n.m {
			switch val := v.(type) {
			case map[string]any:
				nodes = append(nodes, dfsNode{
					m:    val,
					path: append(n.path, k),
				})
			case float64:
				path := strings.Join(n.path, "/")
				agg[path] = append(agg[path], stat{
					stat:  k,
					value: val,
				})
			default:
				log.Error(fmt.Sprintf("unhandled stat: %T", v))
			}

		}
	}

	histograms := map[string]stats.Histogram{}
	buckets := []float64{
		1000,       // 1000us == 1ms
		5000,       // 5ms
		10000,      // 10ms
		50000,      // 50ms
		100000,     // 100ms
		500000,     // 500ms
		1000000,    // 1s
		50000000,   // 5s
		100000000,  // 10s
		1000000000, // 100s

	}
	for path, statList := range agg {
		for _, stat := range statList {
			h, ok := histograms[stat.stat]
			if !ok {
				h = stats.NewHistogram(fmt.Sprintf("kit_scene_load_%s", stat.stat), stats.WithBuckets(buckets), stats.WithUnits("us"))
				histograms[stat.stat] = h
			}
			h.Record(ctx, stat.value)

			cleanedPath := strings.ReplaceAll(path, "/", "_")
			h = stats.NewHistogram(fmt.Sprintf("%s_load_%s", cleanedPath, stat.stat), stats.WithBuckets(buckets), stats.WithUnits("us"))
			h.Record(ctx, stat.value)
		}
	}

	return nil
}

// toInt converts an interface{} numeric value to int.
// Handles int, float64, and other common numeric types that arise from
// JSON unmarshalling (float64) or Playwright ExposeFunction (int).
func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case float64:
		return int(n), true
	case int64:
		return int(n), true
	case float32:
		return int(n), true
	default:
		return 0, false
	}
}

// multipartMessage holds accumulated parts of a chunked message.
type multipartMessage struct {
	eventType string
	numParts  int
	parts     map[int]string // part number -> payload string
}

// reassembleMultipart checks if a payload is a multi-part message and buffers it.
// Returns the reassembled complete payload JSON string and true when all parts are collected,
// or empty string and false if still waiting for parts (or if the message is not multi-part).
func (c *StreamConnection) reassembleMultipart(eventType string, payload any) (string, bool) {
	payloadMap := c.extractPayloadMap(payload)
	if payloadMap == nil {
		return "", false
	}

	// Check for multi-part fields
	numPartsRaw, hasNumParts := payloadMap["numParts"]
	partRaw, hasPart := payloadMap["part"]
	idRaw, hasID := payloadMap["id"]
	if !hasNumParts || !hasPart || !hasID {
		return "", false
	}

	// Playwright ExposeFunction passes JS integers as Go int,
	// while json.Unmarshal into any uses float64. Handle both.
	numParts, ok := toInt(numPartsRaw)
	if !ok {
		log.Warn(fmt.Sprintf("[MULTIPART] numParts is not a number: %T", numPartsRaw))
		return "", false
	}
	part, ok := toInt(partRaw)
	if !ok {
		log.Warn(fmt.Sprintf("[MULTIPART] part is not a number: %T", partRaw))
		return "", false
	}
	id, ok := idRaw.(string)
	if !ok {
		log.Warn(fmt.Sprintf("[MULTIPART] id is not a string: %T", idRaw))
		return "", false
	}

	if numParts <= 1 {
		return "", false
	}
	if part < 1 || part > numParts {
		log.Warn(fmt.Sprintf("[MULTIPART] Invalid part %d for message %s with numParts %d", part, id, numParts))
		return "", false
	}

	// Extract the payload string (chunked messages have payload as a string)
	payloadStr, ok := payloadMap["payload"].(string)
	if !ok {
		log.Warn(fmt.Sprintf("[MULTIPART] payload is not a string for chunked message %s part %d: %T", id, part, payloadMap["payload"]))
		return "", false
	}

	c.multipartBufferMutex.Lock()
	defer c.multipartBufferMutex.Unlock()

	if c.multipartBuffer == nil {
		c.multipartBuffer = make(map[string]*multipartMessage)
	}

	msg, exists := c.multipartBuffer[id]
	if !exists {
		msg = &multipartMessage{
			eventType: eventType,
			numParts:  numParts,
			parts:     make(map[int]string),
		}
		c.multipartBuffer[id] = msg
	}

	msg.parts[part] = payloadStr
	log.Info(fmt.Sprintf("[MULTIPART] Received part %d/%d for message %s", part, numParts, id))

	if len(msg.parts) < numParts {
		return "", true // still waiting for more parts
	}

	// All parts received — concatenate in order
	var combined strings.Builder
	for i := 1; i <= numParts; i++ {
		combined.WriteString(msg.parts[i])
	}
	delete(c.multipartBuffer, id)

	log.Info(fmt.Sprintf("[MULTIPART] Reassembled %d parts for message %s (%d bytes)", numParts, id, combined.Len()))
	return combined.String(), true
}

// CustomEvent represents a custom event message from the streaming application.
type CustomEvent[T any] struct {
	EventType string `json:"event_type"`
	Payload   T      `json:"payload"`
}

// KitLogPayload contains the payload for a kit log message.
type KitLogPayload struct {
	Line string `json:"line"`
}

// LoadEventPayload contains the payload for a kit load event message.
type LoadEventPayload struct {
	Description string  `json:"description"`
	Time        float64 `json:"time"`
	EventType   string  `json:"event_type"`
}

// SceneStats contains USD scene loading statistics.
type SceneStats struct {
	USD USDData `json:"USD"`
}

// USDData contains USD read performance data.
type USDData struct {
	Read ReadData `json:"Read"`
}

// ReadData contains read statistics for different protocols.
type ReadData struct {
	HTTPS []SceneContent `json:"https:"`
}

// SceneContent represents scene content statistics.
// All keys in SceneContent
// are either float64 (meaning a stat)
// Or a map (meaning we are adding to the path
type SceneContent = map[string]any

/*
Example SceneContent:
	"Samples": {
		"Examples": {
            "2024_1": {
				"Rendering": {
                      "Marbles": {
						  "Marbles_Assets.usd": {
                            "duration_us": 582203,
							"bytes": 47119
                        },
						"assets": {
                          "standalone": {
							"SM_board_4": {
                              "SM_board_4.usd": {
								"duration_us": 3071350,
                                "bytes": 2184029
							  }
                            },
*/

type dfsNode struct {
	m    map[string]any
	path []string
}

type stat struct {
	value float64
	stat  string
}

// loadRTTStats extracts round-trip time statistics from WebRTC stats.
func loadRTTStats(ctx context.Context, stats any) (map[string]any, error) {
	out := make(map[string]any)
	arr, ok := stats.([]any)
	if !ok {
		return nil, fmt.Errorf("could not parse type: %T", stats)
	}
	for _, a := range arr {
		m, ok := a.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("could not parse type: %T", a)
		}
		t, ok := m["type"]
		if !ok {
			return nil, fmt.Errorf("could not load 'type'")
		}
		s, ok := t.(string)
		if !ok {
			return nil, fmt.Errorf("could not load 'type' string value")
		}
		if s != "candidate-pair" {
			continue
		}
		// load all candidate-pair stats from the browser internals
		for k, v := range m {
			out[k] = v
		}
	}
	return out, nil
}

// loadVideoStats extracts video-related statistics from WebRTC stats.
// It looks for inbound-rtp stats which contain framesDecoded and other video metrics.
func loadVideoStats(stats any) (map[string]any, error) {
	arr, ok := stats.([]any)
	if !ok {
		return nil, fmt.Errorf("could not parse type: %T", stats)
	}
	for _, a := range arr {
		m, ok := a.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("could not parse type: %T", a)
		}
		t, ok := m["type"]
		if !ok {
			continue
		}
		s, ok := t.(string)
		if !ok {
			continue
		}
		// Look for inbound-rtp stats with video kind
		if s == "inbound-rtp" {
			kind, hasKind := m["kind"]
			if hasKind {
				kindStr, ok := kind.(string)
				if ok && kindStr == "video" {
					return m, nil
				}
			}
		}
	}
	return nil, fmt.Errorf("no inbound-rtp video stats found")
}

// waitForShellResponse waits for a shell command response from the Kit application.
func (c *StreamConnection) waitForShellResponse(ctx context.Context, timeout time.Duration) (err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	c.shellResponseTrigger.L.Lock()
	defer c.shellResponseTrigger.L.Unlock()

	err = waitOnCond(ctx, c.shellResponseTrigger, func() bool { return true })
	if err != nil {
		return fmt.Errorf("shell response did not arrive: %w", err)
	}
	return nil
}

func (c *StreamConnection) WaitForCommandMacro(ctx context.Context, timeout time.Duration) (err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	c.commandMacroResponseTrigger.L.Lock()
	defer c.commandMacroResponseTrigger.L.Unlock()

	err = waitOnCond(ctx, c.commandMacroResponseTrigger, func() bool { return true })
	if err != nil {
		return fmt.Errorf("command macro response did not arrive: %w", err)
	}
	return nil
}

func (c *StreamConnection) EvaluateJS(ctx context.Context, script string) (any, error) {
	_ = ctx
	return c.page.Evaluate(script)
}

// SendKeyPress sends a keyboard event to the browser
func (c *StreamConnection) SendKeyPress(ctx context.Context, key string) error {
	_ = ctx
	return c.page.Keyboard().Press(key)
}

// TakeScreenshot captures a screenshot of the current browser page or a specific DOM element
func (c *StreamConnection) TakeScreenshot(domElement ...string) ([]byte, error) {
	if len(domElement) > 0 && domElement[0] != "" {
		return c.page.Locator(domElement[0]).Screenshot()
	}
	return c.page.Screenshot()
}

// SetViewportSize changes the browser viewport size
func (c *StreamConnection) SetViewportSize(width, height int) error {
	return c.page.SetViewportSize(width, height)
}

func (c *StreamConnection) SetCookie(cookie Cookie) error {
	if cookie.Name == "" {
		return fmt.Errorf("cookie name is required")
	}
	if cookie.Path == "" {
		cookie.Path = "/"
	}
	targetURL := cookie.URL
	if targetURL == "" {
		targetURL = c.req.URL
	}
	if targetURL == "" {
		return fmt.Errorf("cookie URL is required")
	}
	parsedURL, err := url.Parse(targetURL)
	if err != nil {
		return fmt.Errorf("invalid cookie URL %q: %w", targetURL, err)
	}
	if parsedURL.Scheme == "" || parsedURL.Host == "" {
		return fmt.Errorf("cookie URL must include scheme and host: %q", targetURL)
	}
	originURL := fmt.Sprintf("%s://%s/", parsedURL.Scheme, parsedURL.Host)

	return c.page.Context().AddCookies([]playwright.OptionalCookie{
		{
			Name:  cookie.Name,
			Value: cookie.Value,
			URL:   playwright.String(originURL),
		},
	})
}

// MeasureAverageFPSRequest contains parameters for measuring average FPS.
type MeasureAverageFPSRequest struct {
	Duration   time.Duration     `default:"1s" helptext:"Duration to measure FPS for"`
	Attributes []stats.Attribute `helptext:"Optional attributes to tag the FPS measurements (e.g., run number, descriptor)"`
}

// MeasureAverageFPSResponse contains the results of an FPS measurement.
type MeasureAverageFPSResponse struct {
	AverageKitFPS float64
	AverageRTCFPS float64
}

// CheckFPSAvailability checks if FPS messages are being emitted by waiting for a short period
func (c *StreamConnection) CheckFPSAvailability(ctx context.Context, waitDuration time.Duration) bool {
	kitFPSChan := make(chan struct{}, 1)
	rtcFPSChan := make(chan struct{}, 1)

	// Create a context with timeout
	checkCtx, cancel := context.WithTimeout(ctx, waitDuration)
	defer cancel()

	// Create a message handler to detect FPS values
	handler := func(eventType string, payload any) {
		switch eventType {
		case "fps":
			select {
			case kitFPSChan <- struct{}{}:
			default:
			}
		case "stream_stats":
			select {
			case rtcFPSChan <- struct{}{}:
			default:
			}
		}
	}
	c.SetEventHandler(handler)

	// Wait for either FPS messages or timeout
	kitAvailable := false
	rtcAvailable := false

	for {
		select {
		case <-kitFPSChan:
			kitAvailable = true
			if rtcAvailable {
				log.Info("FPS messages available (both Kit and RTC)")
				return true
			}
		case <-rtcFPSChan:
			rtcAvailable = true
			if kitAvailable {
				log.Info("FPS messages available (both Kit and RTC)")
				return true
			}
		case <-checkCtx.Done():
			if kitAvailable || rtcAvailable {
				log.Warn(fmt.Sprintf("Partial FPS availability (Kit: %v, RTC: %v)", kitAvailable, rtcAvailable))
				return true // Allow partial availability
			}
			log.Warn("No FPS messages detected during availability check")
			return false
		}
	}
}

// MeasureAverageFPS measures the average FPS over a specified duration.
// It collects both Kit FPS and RTC FPS samples and returns the averages.
func (c *StreamConnection) MeasureAverageFPS(ctx context.Context, req MeasureAverageFPSRequest) (resp MeasureAverageFPSResponse, err error) {
	// Initialize histograms on first use (after OTLP provider is configured)
	initHistograms()

	err = defaults.Set(&req)
	if err != nil {
		return resp, fmt.Errorf("could not set defaults: %w", err)
	}

	// Create channels to collect FPS samples
	kitFPSChan := make(chan float64, 1000)
	rtcFPSChan := make(chan float64, 1000)

	// Create a context with timeout
	ctx, cancel := context.WithTimeout(ctx, req.Duration)
	defer cancel()

	// Start FPS measurement
	c.StartFPSMeasurement()
	defer c.StopFPSMeasurement()

	// Select histograms based on the descriptor attribute
	kitFPS := measureAverageKitFPSHist
	rtcFPS := measureAverageRTCFPSHist

	// Check for descriptor attribute to use custom histograms
	// This allows any task to specify a custom metric name without hardcoding task-specific logic
	var descriptor string
	for _, attr := range req.Attributes {
		if attr.Key == "descriptor" {
			if descriptorVal, ok := attr.Value.(string); ok {
				descriptor = descriptorVal
				break
			}
		}
	}

	// If a descriptor is provided, create custom histograms dynamically
	// OpenTelemetry SDK automatically caches instruments with the same name, so this is efficient
	if descriptor != "" {
		kitFPS = stats.NewHistogram(
			descriptor+"_kit_fps",
			stats.WithUnits("fps"),
			stats.WithDescription(fmt.Sprintf("Kit FPS measurements for %s", descriptor)),
			stats.WithBuckets(fpsBuckets),
		)
		rtcFPS = stats.NewHistogram(
			descriptor+"_rtc_fps",
			stats.WithUnits("fps"),
			stats.WithDescription(fmt.Sprintf("RTC FPS measurements for %s", descriptor)),
			stats.WithBuckets(fpsBuckets),
		)
	}

	// Create a goroutine to collect FPS samples
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()

		// Create a message handler to capture FPS values
		handler := func(eventType string, payload any) {
			// Check if context is cancelled to avoid panic on closed channels
			select {
			case <-ctx.Done():
				return
			default:
			}
			if eventType == "fps" {
				payloadMap := c.extractPayloadMap(payload)
				if payloadMap == nil {
					return
				}

				// Check if fps is nested inside a "payload" field
				var fpsVal float64
				var ok bool
				if nestedPayload, hasNested := payloadMap["payload"].(map[string]any); hasNested {
					fpsVal, ok = nestedPayload["fps"].(float64)
				} else {
					fpsVal, ok = payloadMap["fps"].(float64)
				}

				if ok {
					select {
					case kitFPSChan <- fpsVal:
						kitFPS.Record(ctx, fpsVal, req.Attributes...)
					case <-ctx.Done():
						return
					}
				}
			}
		}

		// Register the message handler
		c.SetEventHandler(handler)
		// Wait for the measurement duration
		<-ctx.Done()
	}()

	// Goroutine 2: Collect RTC FPS from WebRTC stats API
	wg.Add(1)
	go func() {
		defer wg.Done()

		// Sample WebRTC stats every second to calculate FPS
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()

		var lastFramesDecoded float64
		var lastTimestamp time.Time
		firstSample := true

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Query WebRTC stats
				out, err := c.page.Evaluate(`
					async (_) => {
						const statsArray = [];
						// rc = RagnarokClient (may be minified); pc = RTCPeerConnection.
						// See getPeerConnectionState for full explanation of this internal path.
						const pc = window.AppStreamer._stream._ragnarokApp._streamClient.rc?.pc;
						if (!pc) { return statsArray; }
						const report = await pc.getStats();
						report.forEach(stat => { statsArray.push(stat); });
						return statsArray;
					}
				`)
				if err != nil {
					log.Warn("Failed to query WebRTC stats for FPS", "error", err.Error())
					continue
				}

				videoStats, err := loadVideoStats(out)
				if err != nil {
					log.Warn("Failed to extract video stats", "error", err.Error())
					continue
				}

				// Extract framesDecoded
				framesDecodedRaw, ok := videoStats["framesDecoded"]
				if !ok {
					log.Warn("framesDecoded not found in video stats")
					continue
				}

				var framesDecoded float64
				switch v := framesDecodedRaw.(type) {
				case float64:
					framesDecoded = v
				case int:
					framesDecoded = float64(v)
				default:
					log.Warn("framesDecoded has wrong type", "type", fmt.Sprintf("%T", framesDecodedRaw))
					continue
				}

				currentTime := time.Now()

				// Skip first sample as we need two samples to calculate FPS
				if firstSample {
					lastFramesDecoded = framesDecoded
					lastTimestamp = currentTime
					firstSample = false
					continue
				}

				// Calculate FPS from the difference in framesDecoded
				framesDelta := framesDecoded - lastFramesDecoded
				timeDelta := currentTime.Sub(lastTimestamp).Seconds()

				// This prevents extremely high FPS values caused by ticker drift or timing glitches
				// Also filters out stale measurements from long delays (abnormal)
				if timeDelta >= 0.5 && timeDelta <= 2.0 && framesDelta >= 0 {
					fps := framesDelta / timeDelta
					log.Debug("WebRTC Stats API FPS", "fps", fps, "framesDelta", framesDelta, "timeDelta", timeDelta)
					select {
					case rtcFPSChan <- fps:
						rtcFPS.Record(ctx, fps, req.Attributes...)
					case <-ctx.Done():
						return
					}
				} else {
					log.Warn("Skipping RTC FPS measurement due to abnormal time delta", "timeDelta", timeDelta, "framesDelta", framesDelta)
				}

				lastFramesDecoded = framesDecoded
				lastTimestamp = currentTime
			}
		}
	}()

	// Wait for collection to complete
	wg.Wait()

	// Close channels after all goroutines have finished
	close(kitFPSChan)
	close(rtcFPSChan)

	// Calculate averages
	var totalKitFPS, totalRTCFPS float64
	var kitSamples, rtcSamples []float64

	for fps := range kitFPSChan {
		kitSamples = append(kitSamples, fps)
		totalKitFPS += fps
	}
	for fps := range rtcFPSChan {
		rtcSamples = append(rtcSamples, fps)
		totalRTCFPS += fps
	}

	if len(kitSamples) == 0 || len(rtcSamples) == 0 {
		return resp, fmt.Errorf("no FPS samples collected during measurement period")
	}

	return MeasureAverageFPSResponse{
		AverageKitFPS: totalKitFPS / float64(len(kitSamples)),
		AverageRTCFPS: totalRTCFPS / float64(len(rtcSamples)),
	}, nil
}
