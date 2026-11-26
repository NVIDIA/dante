// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"context"
	"fmt"
	"image"
	"time"

	"github.com/creasty/defaults"
)

func (c *MockStreamConnection) SimulateNetworkDisruption(ctx context.Context, req SimulateNetworkDisruptionRequest) error {
	recordMockAction("SimulateNetworkDisruption", req)
	_ = ctx
	return nil
}

func (c *MockStreamConnection) EvaluateJS(ctx context.Context, script string) (any, error) {
	recordMockAction("EvaluateJS", map[string]interface{}{
		"script": script,
	})
	_ = ctx
	return mockEvaluate(script, c.req.ViewportWidth, c.req.ViewportHeight), nil
}

func (c *MockStreamConnection) SendKeyPress(ctx context.Context, key string) error {
	recordMockAction("SendKeyPress", map[string]interface{}{
		"key": key,
	})
	_ = ctx
	return nil
}

func (c *MockStreamConnection) TakeScreenshot(domElement ...string) ([]byte, error) {
	c.mockMu.Lock()
	c.mockSeq++
	seq := c.mockSeq
	c.mockMu.Unlock()
	return mockScreenshotPNG(c.req.ViewportWidth, c.req.ViewportHeight, seq)
}

func (c *MockStreamConnection) SetViewportSize(width, height int) error {
	recordMockAction("SetViewportSize", map[string]interface{}{
		"width":  width,
		"height": height,
	})
	c.req.ViewportWidth = width
	c.req.ViewportHeight = height
	return nil
}

func (c *MockStreamConnection) CheckFPSAvailability(ctx context.Context, waitDuration time.Duration) bool {
	recordMockAction("CheckFPSAvailability", map[string]interface{}{
		"wait_duration": waitDuration.String(),
	})
	_ = ctx
	return true
}

func (c *MockStreamConnection) MeasureAverageFPS(ctx context.Context, req MeasureAverageFPSRequest) (MeasureAverageFPSResponse, error) {
	recordMockAction("MeasureAverageFPS", req)
	_ = ctx
	return MeasureAverageFPSResponse{
		AverageKitFPS: 60,
		AverageRTCFPS: 60,
	}, nil
}

func (c *MockStreamConnection) ScrapeWebView(ctx context.Context, req ScrapeViewRequest) (image.Image, error) {
	if err := defaults.Set(&req); err != nil {
		return nil, fmt.Errorf("could not set defaults: %w", err)
	}
	recordMockAction("ScrapeWebView", req)
	_ = ctx
	return mockImage(c.req.ViewportWidth, c.req.ViewportHeight), nil
}

func (c *MockStreamConnection) MeasureInputLatency(ctx context.Context, req MeasureInputLatencyRequest) (MeasureInputLatencyResponse, error) {
	recordMockAction("MeasureInputLatency", req)
	_ = ctx
	return MeasureInputLatencyResponse{
		AverageLatency: 25 * time.Millisecond,
	}, nil
}

func (c *MockStreamConnection) ExecuteMacro(ctx context.Context, req ExecuteMacroRequest) (ExecuteMacroResponse, error) {
	recordMockAction("ExecuteMacro", req)
	_ = ctx
	return ExecuteMacroResponse{
		MacroResult:      "SAMPLES_COMPLETE",
		ProcessedSamples: 1,
	}, nil
}

func (c *MockStreamConnection) ExecuteAndLogCommand(ctx context.Context, req ExecuteAndLogCommandRequest) (ExecuteAndLogCommandResponse, error) {
	recordMockAction("ExecuteAndLogCommand", req)
	_ = ctx
	return ExecuteAndLogCommandResponse{}, nil
}
