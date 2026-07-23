// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser_test

import (
	"context"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/kitwebexerciser"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/streamer"
)

// TestWebRTCMesquite runs the Mesquite complex scene load test against a live streaming server.
// This test is disabled by default and requires explicit environment configuration.
//
// Environment variables:
//   - WEBRTC_TEST_ENABLED: Set to "true" to enable the test (default: disabled)
//   - WEBRTC_SIGNALING_SERVER: Signaling server address (required, e.g., "127.0.0.1")
//   - WEBRTC_SIGNALING_PORT: Signaling server port (default: 49100)
func TestWebRTCMesquite(t *testing.T) {
	// Check if test is enabled
	testEnabled := os.Getenv("WEBRTC_TEST_ENABLED")
	if testEnabled != "true" {
		t.Skip("WebRTC integration test disabled. Set WEBRTC_TEST_ENABLED=true to enable.")
	}

	// Load signaling server address (required)
	signalingServer := os.Getenv("WEBRTC_SIGNALING_SERVER")
	if signalingServer == "" {
		t.Fatal("WEBRTC_SIGNALING_SERVER environment variable is required")
	}

	// Load signaling port (default: 49100)
	signalingPortStr := os.Getenv("WEBRTC_SIGNALING_PORT")
	signalingPort := 49100
	if signalingPortStr != "" {
		port, err := strconv.Atoi(signalingPortStr)
		if err != nil {
			t.Fatalf("Invalid WEBRTC_SIGNALING_PORT: %s", signalingPortStr)
		}
		signalingPort = port
	}

	log.Notice("Starting Mesquite WebRTC integration test",
		"signalingServer", signalingServer,
		"signalingPort", signalingPort)

	ctx := context.Background()

	// Pick a random high port in the ephemeral range
	streamerPort := 50000 + rand.Intn(15000) // Random port between 50000-64999
	log.Notice("Starting streamer web server", "port", streamerPort)

	server, err := streamer.NewServer(streamer.Config{
		Host: "127.0.0.1",
		Port: streamerPort,
	})
	if err != nil {
		t.Fatalf("Failed to create streamer server: %v", err)
	}

	// Start server in background
	go func() {
		if err := server.Listen(); err != nil && err != http.ErrServerClosed {
			log.Error("Streamer server error", "error", err.Error())
		}
	}()

	// Give server time to start
	time.Sleep(500 * time.Millisecond)
	log.Notice("Streamer web server started", "port", streamerPort)

	// Create the test specification for mesquite
	spec := createMesquiteTestSpec()

	// Build streaming URL with the actual port
	streamURL := fmt.Sprintf("http://localhost:%d?signalingserver=%s&signalingport=%d&mediaserver=%s&autoconnect=true&showControls=true&width=1920&height=1080&fps=60&authenticate=false&nativeTouchEvents=true&maxReconnects=0&connectivityTimeout=10000&useNVCF=true",
		streamerPort, signalingServer, signalingPort, signalingServer)

	// Create stream connection
	log.Notice("Creating stream connection", "url", streamURL)
	conn, err := streamer.CreateStreamConnection(ctx, streamer.StreamConnectionRequest{
		Browser:        streamer.BrowserChromium,
		URL:            streamURL,
		PageWaitDur:    120 * time.Second, // 2 minute connection timeout
		ViewportWidth:  1920,
		ViewportHeight: 1080,
		ClientID:       0,
	})
	if err != nil {
		t.Fatalf("Failed to create stream connection: %v", err)
	}
	defer conn.Close()

	log.Notice("Stream connection established, starting test")

	// Run the test
	report, err := kitwebexerciser.RunTest(ctx, spec, conn)
	if err != nil {
		t.Fatalf("Test execution failed: %v", err)
	}

	// Log results
	if !report.Success {
		t.Errorf("Test failed: %s", report.Error)
	}

	log.Notice("Test completed",
		"success", report.Success,
		"duration", report.Duration,
		"steps", len(report.StepResults))

	// Log timing details
	for stage, timing := range report.Timings {
		log.Info("Stage timing",
			"stage", stage,
			"duration", timing.Duration)
	}

	// Log individual step results
	for _, stepResult := range report.StepResults {
		if stepResult.Success {
			log.Info("Step succeeded",
				"step", stepResult.StepNumber,
				"name", stepResult.Name,
				"duration", stepResult.Duration)
		} else {
			log.Error("Step failed",
				"step", stepResult.StepNumber,
				"name", stepResult.Name,
				"error", stepResult.Error,
				"duration", stepResult.Duration)
		}
	}
}

// createMesquiteTestSpec creates the test specification for the Mesquite complex scene load test.
// This is based on the siemens/mesquite.yaml test from kit-webrtc-tester.
func createMesquiteTestSpec() kitwebexerciser.TestSpec {
	return kitwebexerciser.TestSpec{
		TestCase: kitwebexerciser.TestCase{
			Name:        "Mesquite Complex Scene Load Test",
			Description: "Load all Mesquite assets, measure load time, capture screenshot",
			Steps: []kitwebexerciser.TestStep{
				{
					ID:           "before-screenshot",
					Name:         "Capture before loading",
					Action:       "screenshot",
					Filepath:     "siemens/mesquite/before.png",
					MaxThreshold: 5.0,
				},
				{
					ID:     "add-all-assets",
					Name:   "Add all Mesquite assets",
					Action: "sendJson",
					Payload: map[string]interface{}{
						"event_type": "AddReferenceWithAssetResolver",
						"payload": map[string]interface{}{
							"filenames": []string{
								"PepsiCo_Mesquite_ANCRA_V1_opt.usdz",
							},
							"mx_asset_ids": []string{
								"mesquite_ancra_v1",
							},
						},
					},
				},
				{
					ID:      "wait-all-assets",
					Name:    "Wait for all assets to load",
					Action:  "waitForJson",
					Timeout: 600000, // 10 minutes for ~12GB
					Rules: []kitwebexerciser.ValidationRule{
						{
							Field:    "event_type",
							Operator: "equals",
							Value:    "Client_AddReferenceWithAssetResolver",
						},
					},
					OutputFile: "siemens/mesquite/wait-all-assets-response.json",
				},
				{
					ID:      "wait-stage-loaded",
					Name:    "Wait for stage to finish loading",
					Action:  "waitForJson",
					Timeout: 900000, // 15 minutes for ~12GB
					Rules: []kitwebexerciser.ValidationRule{
						{
							Field:    "event_type",
							Operator: "equals",
							Value:    "StageEvent",
						},
						{
							Field:    "payload.action",
							Operator: "equals",
							Value:    "loaded",
						},
						{
							Field:    "payload.status",
							Operator: "equals",
							Value:    "success",
						},
					},
					OutputFile: "siemens/mesquite/wait-stage-loaded-response.json",
				},
				{
					ID:     "focus",
					Name:   "Focus camera on world",
					Action: "sendJson",
					Payload: map[string]interface{}{
						"event_type": "FocusCameraEvent",
						"payload": map[string]interface{}{
							"prim_path":         "/World",
							"smooth_transition": false,
						},
					},
				},
				{
					ID:      "wait-focus",
					Name:    "Wait for camera focus",
					Action:  "waitForJson",
					Timeout: 60000,
					Rules: []kitwebexerciser.ValidationRule{
						{
							Field:    "event_type",
							Operator: "equals",
							Value:    "Client_FocusCameraEvent",
						},
					},
				},
				{
					Name:     "Wait for rendering to settle",
					Action:   "sleep",
					Duration: 10000,
				},
				{
					ID:           "loaded-screenshot",
					Name:         "Capture fully loaded scene",
					Action:       "screenshot",
					Filepath:     "siemens/mesquite/loaded.png",
					MaxThreshold: 5.0,
				},
			},
		},
	}
}
