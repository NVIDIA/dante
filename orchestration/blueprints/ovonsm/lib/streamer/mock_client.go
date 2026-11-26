// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"

	"github.com/creasty/defaults"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type MockStreamConnection struct {
	*StreamConnection
	mockMu  sync.Mutex
	mockSeq uint64
}

func newMockStreamConnection(req StreamConnectionRequest) (Connection, error) {
	recordMockAction("CreateStreamConnection", req)
	if err := defaults.Set(&req); err != nil {
		return nil, err
	}

	base := &StreamConnection{
		req:      req,
		clientID: req.ClientID,

		sceneReadyTrigger: sync.NewCond(new(sync.Mutex)),

		shellResponseTrigger: sync.NewCond(new(sync.Mutex)),
		shellResponses:       make(chan shellResponse, 100),

		commandMacroResponseTrigger: sync.NewCond(new(sync.Mutex)),
		commandMacroResponses:       make(chan commandMacroResponse, 100),

		streamReadyBlocker:     make(chan struct{}),
		streamReadyBlockCloser: new(sync.Once),

		streamErrorOnce: new(sync.Once),
	}
	out := &MockStreamConnection{StreamConnection: base}

	out.streamReadyBlockCloser.Do(func() { close(out.streamReadyBlocker) })
	out.sceneReadyTrigger.L.Lock()
	out.sceneReady = true
	out.sceneReadyTrigger.L.Unlock()

	return out, nil
}

func recordMockAction(action string, payload interface{}) {
	_ = dante_exec.RecordActionEvent("streamer "+action, payload)
}

func mockScreenshotPNG(width, height int, seq uint64) ([]byte, error) {
	img := mockSnapshotImage(width, height, seq)
	buf := bytes.NewBuffer(nil)
	if err := png.Encode(buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func mockSnapshotImage(width, height int, seq uint64) image.Image {
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fill := snapshotColor(seq)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func snapshotColor(seq uint64) color.RGBA {
	// Cheap xorshift-based mixing so each snapshot call gets a distinct color.
	x := seq + 0x9e3779b97f4a7c15
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	return color.RGBA{
		R: uint8(x),
		G: uint8(x >> 8),
		B: uint8(x >> 16),
		A: 255,
	}
}

func mockImage(width, height int) image.Image {
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	fill := color.RGBA{R: 24, G: 24, B: 24, A: 255}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	return img
}

func mockEvaluate(script string, width, height int) any {
	normalized := strings.ToLower(script)
	if strings.Contains(normalized, "getstats") {
		if width <= 0 {
			width = 1280
		}
		if height <= 0 {
			height = 720
		}
		return []any{
			map[string]any{
				"type":                 "candidate-pair",
				"currentRoundTripTime": 0.02,
			},
			map[string]any{
				"type":          "inbound-rtp",
				"kind":          "video",
				"mediaType":     "video",
				"frameWidth":    float64(width),
				"frameHeight":   float64(height),
				"framesDecoded": 1200.0,
			},
		}
	}
	return map[string]any{}
}
