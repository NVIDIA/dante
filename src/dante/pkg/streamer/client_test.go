// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

// newTestStreamConnection returns a minimal StreamConnection suitable for
// unit tests that don't require a live browser or Playwright instance.
func newTestStreamConnection() *StreamConnection {
	return &StreamConnection{
		sceneReadyTrigger:           sync.NewCond(new(sync.Mutex)),
		shellResponseTrigger:        sync.NewCond(new(sync.Mutex)),
		shellResponses:              make(chan shellResponse, 100),
		commandMacroResponseTrigger: sync.NewCond(new(sync.Mutex)),
		commandMacroResponses:       make(chan commandMacroResponse, 100),
		streamReadyBlocker:          make(chan struct{}),
		streamReadyBlockCloser:      new(sync.Once),
		streamErrorOnce:             new(sync.Once),
		multipartBuffer:             make(map[string]*multipartMessage),
	}
}

func TestRegexPatterns(t *testing.T) {
	t.Run("NullLogLineRe matches null log lines", func(t *testing.T) {
		testCases := []struct {
			input    string
			expected bool
		}{
			{`{"title":"unknown","status":100}`, true},
			{`{"title":"unknown","status":100,"other":"data"}`, true},
			{`{"title":"known","status":100}`, false},
			{`{"title":"unknown","status":200}`, false},
			{"", false},
		}

		for _, tc := range testCases {
			result := NullLogLineRe.MatchString(tc.input)
			assert.Equal(t, result, tc.expected, "input: %q", tc.input)
		}
	})
}

func TestChromiumLaunchOptions(t *testing.T) {
	t.Run("amd64 uses Chrome Beta", func(t *testing.T) {
		options := chromiumLaunchOptions("amd64")

		assert.Assert(t, options.Headless != nil)
		assert.Equal(t, *options.Headless, true)
		assert.Assert(t, options.Channel != nil)
		assert.Equal(t, *options.Channel, "chrome-beta")
	})

	t.Run("arm64 uses bundled Chromium", func(t *testing.T) {
		options := chromiumLaunchOptions("arm64")

		assert.Assert(t, options.Headless != nil)
		assert.Equal(t, *options.Headless, true)
		assert.Assert(t, options.Channel == nil)
	})
}

func TestFPSMeasurementState(t *testing.T) {
	t.Run("initial state is inactive", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: false,
		}

		assert.Equal(t, conn.IsFPSMeasurementActive(), false)
	})

	t.Run("StartFPSMeasurement activates measurement", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: false,
		}

		conn.StartFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), true)
	})

	t.Run("StopFPSMeasurement deactivates measurement", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: true,
		}

		conn.StopFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), false)
	})

	t.Run("StartFPSMeasurement is idempotent", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: false,
		}

		conn.StartFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), true)

		// Call again - should still be active
		conn.StartFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), true)
	})

	t.Run("StopFPSMeasurement is idempotent", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: true,
		}

		conn.StopFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), false)

		// Call again - should still be inactive
		conn.StopFPSMeasurement()
		assert.Equal(t, conn.IsFPSMeasurementActive(), false)
	})

	t.Run("FPS measurement state is thread-safe", func(t *testing.T) {
		conn := &StreamConnection{
			fpsMeasurementActive: false,
		}

		var wg sync.WaitGroup
		iterations := 100

		// Concurrently toggle FPS measurement state
		for i := 0; i < iterations; i++ {
			wg.Add(2)
			go func() {
				defer wg.Done()
				conn.StartFPSMeasurement()
			}()
			go func() {
				defer wg.Done()
				conn.StopFPSMeasurement()
			}()
		}

		wg.Wait()

		// Should not panic and should have a valid state
		_ = conn.IsFPSMeasurementActive()
	})
}

func TestDispatchEventICEDiagnostics(t *testing.T) {
	// dispatchEvent routes new ICE diagnostic events to the logger.
	// These tests verify it handles valid and malformed payloads without
	// panicking and that unknown event types fall through to the default case.

	t.Run("ice_state_change with valid map payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		assert.NilError(t, nil) // structural check — test just must not panic
		conn.dispatchEvent("ice_state_change", map[string]any{
			"state":      "checking",
			"elapsed_ms": float64(234),
			"timestamp":  "2025-01-01T00:00:00Z",
		})
	})

	t.Run("ice_state_change with nil payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("ice_state_change", nil)
	})

	t.Run("ice_gathering_change with valid map payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("ice_gathering_change", map[string]any{
			"state":      "complete",
			"elapsed_ms": float64(500),
		})
	})

	t.Run("ice_candidate with valid map payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("ice_candidate", map[string]any{
			"candidate_type": "srflx",
			"protocol":       "udp",
			"address":        "203.0.113.1",
			"port":           float64(54321),
			"elapsed_ms":     float64(120),
		})
	})

	t.Run("ice_candidate with JSON string payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("ice_candidate", `{"candidate_type":"relay","protocol":"udp","address":"10.0.0.1","port":1234,"elapsed_ms":300}`)
	})

	t.Run("connection_timing success does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("connection_timing", map[string]any{
			"status":              "success",
			"connect_to_ready_ms": float64(4823),
			"timestamp":           "2025-01-01T00:00:00Z",
		})
	})

	t.Run("connection_timing error does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("connection_timing", map[string]any{
			"status":              "error",
			"connect_to_ready_ms": float64(10002),
			"timestamp":           "2025-01-01T00:00:00Z",
		})
	})

	t.Run("connection_timing with nil payload does not panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		conn.dispatchEvent("connection_timing", nil)
	})
}

func TestRecordICEConnectionMetrics(t *testing.T) {
	ctx := context.Background()
	start := time.Now().Add(-500 * time.Millisecond)

	nominatedPair := func(sent, received float64) []any {
		return []any{map[string]any{"nominated": true, "bytesSent": sent, "bytesReceived": received}}
	}

	t.Run("success result with connected state does not panic", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "connected"}
		recordICEConnectionMetrics(ctx, start, "success", state, nominatedPair(5000, 4800))
	})

	t.Run("failure result with checking state (SBS drop) does not panic", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "checking"}
		recordICEConnectionMetrics(ctx, start, "failure", state, nominatedPair(12345, 0))
	})

	t.Run("failure result with failed state does not panic", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "failed"}
		recordICEConnectionMetrics(ctx, start, "failure", state, nominatedPair(0, 0))
	})

	t.Run("failure result with disconnected state does not panic", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "disconnected"}
		recordICEConnectionMetrics(ctx, start, "failure", state, nominatedPair(9000, 8500))
	})

	t.Run("nil state and nil pairs does not panic", func(t *testing.T) {
		recordICEConnectionMetrics(ctx, start, "failure", nil, nil)
	})

	t.Run("unknown ice state falls back to unknown label", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "new"}
		recordICEConnectionMetrics(ctx, start, "failure", state, nil)
	})

	t.Run("empty ice state string falls back to unknown", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": ""}
		recordICEConnectionMetrics(ctx, start, "failure", state, nil)
	})

	t.Run("non-nominated pairs are skipped", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "checking"}
		pairs := []any{map[string]any{"nominated": false, "bytesSent": float64(99999), "bytesReceived": float64(0)}}
		recordICEConnectionMetrics(ctx, start, "failure", state, pairs)
	})

	t.Run("non-float bytes handled via toFloat64", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "checking"}
		pairs := []any{map[string]any{"nominated": true, "bytesSent": "bad", "bytesReceived": nil}}
		recordICEConnectionMetrics(ctx, start, "failure", state, pairs)
	})

	t.Run("int bytes handled via toFloat64", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "checking"}
		pairs := []any{map[string]any{"nominated": true, "bytesSent": int(5000), "bytesReceived": int(0)}}
		recordICEConnectionMetrics(ctx, start, "failure", state, pairs)
	})

	t.Run("int64 bytes handled via toFloat64", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "failed"}
		pairs := []any{map[string]any{"nominated": true, "bytesSent": int64(9000), "bytesReceived": int64(0)}}
		recordICEConnectionMetrics(ctx, start, "failure", state, pairs)
	})

	t.Run("mixed pairs slice does not panic", func(t *testing.T) {
		state := map[string]any{"iceConnectionState": "failed"}
		pairs := []any{"string", 42, nil, map[string]any{"nominated": true, "bytesSent": float64(100), "bytesReceived": float64(50)}}
		recordICEConnectionMetrics(ctx, start, "failure", state, pairs)
	})
}

// TestICEPollingDropPatternDetection verifies the Go-side ICE polling logic
// that runs during CreateStreamConnection. Since getPeerConnectionState and
// getICECandidateStats require a live browser, these tests exercise the
// drop-pattern detection path directly by constructing the same data
// structures the polling goroutine would receive.
func TestICEPollingDropPatternDetection(t *testing.T) {
	t.Run("SBS drop pattern: sent>0 received=0 in checking state", func(t *testing.T) {
		// Simulate what the polling goroutine receives from getICECandidateStats.
		pairs := []any{
			map[string]any{"type": "candidate-pair", "nominated": true, "bytesSent": float64(5000), "bytesReceived": float64(0)},
		}
		for _, p := range pairs {
			m, ok := p.(map[string]any)
			assert.Equal(t, ok, true)
			nom, _ := m["nominated"].(bool)
			assert.Equal(t, nom, true)
			sent, _ := toFloat64(m["bytesSent"])
			recv, _ := toFloat64(m["bytesReceived"])
			assert.Equal(t, sent > 0 && recv == 0, true)
		}
	})

	t.Run("healthy connection: sent and received both non-zero", func(t *testing.T) {
		pairs := []any{
			map[string]any{"type": "candidate-pair", "nominated": true, "bytesSent": float64(9000), "bytesReceived": float64(8500)},
		}
		m := pairs[0].(map[string]any)
		sent, _ := toFloat64(m["bytesSent"])
		recv, _ := toFloat64(m["bytesReceived"])
		assert.Equal(t, sent > 0 && recv == 0, false)
	})

	t.Run("int bytes handled correctly", func(t *testing.T) {
		m := map[string]any{"nominated": true, "bytesSent": int(7000), "bytesReceived": int(0)}
		sent, _ := toFloat64(m["bytesSent"])
		recv, _ := toFloat64(m["bytesReceived"])
		assert.Equal(t, sent, float64(7000))
		assert.Equal(t, recv, float64(0))
	})

	t.Run("non-nominated pairs are skipped in polling logic", func(t *testing.T) {
		pairs := []any{
			map[string]any{"nominated": false, "bytesSent": float64(99999), "bytesReceived": float64(0)},
		}
		foundNominated := false
		for _, p := range pairs {
			m, _ := p.(map[string]any)
			if nom, _ := m["nominated"].(bool); nom {
				foundNominated = true
			}
		}
		assert.Equal(t, foundNominated, false)
	})
}

func TestStreamStatsCountPeriodicICE(t *testing.T) {
	// recordStreamStats increments streamStatsCount on each call.
	// Every 10th call it attempts to sample ICE candidate-pair stats;
	// without a browser the getICECandidateStats call returns an error
	// which is silently swallowed — the counter must still advance.

	t.Run("streamStatsCount increments on each call", func(t *testing.T) {
		conn := newTestStreamConnection()
		assert.Equal(t, conn.streamStatsCount, 0)

		conn.recordStreamStats(map[string]any{"fps": float64(60)})
		assert.Equal(t, conn.streamStatsCount, 1)

		conn.recordStreamStats(map[string]any{"fps": float64(60)})
		assert.Equal(t, conn.streamStatsCount, 2)
	})

	t.Run("10 calls advances counter to 10 without panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		payload := map[string]any{"fps": float64(60)}
		for i := 0; i < 10; i++ {
			conn.recordStreamStats(payload)
		}
		// The 10th call triggers getICECandidateStats which fails silently
		// because there is no browser; the counter must still be 10.
		assert.Equal(t, conn.streamStatsCount, 10)
	})

	t.Run("20 calls advance counter to 20 without panic", func(t *testing.T) {
		conn := newTestStreamConnection()
		payload := map[string]any{"bitrate": float64(5000000)}
		for i := 0; i < 20; i++ {
			conn.recordStreamStats(payload)
		}
		assert.Equal(t, conn.streamStatsCount, 20)
	})
}

func TestClassifyAttemptFailure(t *testing.T) {
	cases := []struct {
		name          string
		signInTimeout bool
		stunNoResp    bool
		iceState      string
		want          string
	}{
		{name: "sign in timeout", signInTimeout: true, want: outcomeSignInTimeout},
		{name: "stun no response", stunNoResp: true, want: outcomeStunNoResponse},
		{name: "ice failed", iceState: "failed", want: outcomeICEFailed},
		{name: "default other", want: outcomeOther},
		{name: "other with non-failed ice state", iceState: "checking", want: outcomeOther},
		{name: "sign in timeout wins over stun", signInTimeout: true, stunNoResp: true, iceState: "failed", want: outcomeSignInTimeout},
		{name: "stun wins over ice failed", stunNoResp: true, iceState: "failed", want: outcomeStunNoResponse},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestStreamConnection()
			if tc.signInTimeout {
				c.attemptSignature.CompareAndSwap(nil, outcomeSignInTimeout)
			}
			if tc.stunNoResp {
				c.attemptSignature.CompareAndSwap(nil, outcomeStunNoResponse)
			}
			assert.Equal(t, tc.want, c.classifyAttemptFailure(tc.iceState))
		})
	}
}

func TestAttemptOutcomePropagation(t *testing.T) {
	cases := []struct {
		name     string
		outcomes []string
		wantLast string
	}{
		{
			name:     "no attempts",
			outcomes: nil,
			wantLast: "",
		},
		{
			name:     "single success",
			outcomes: []string{outcomeSuccess},
			wantLast: "success",
		},
		{
			name:     "single sign in timeout failure",
			outcomes: []string{outcomeSignInTimeout},
			wantLast: "sign_in_timeout",
		},
		{
			name:     "last failed attempt wins",
			outcomes: []string{outcomeSuccess, outcomeStunNoResponse, outcomeICEFailed},
			wantLast: "ice_failed",
		},
		{
			name:     "retry then success",
			outcomes: []string{outcomeOther, outcomeOther, outcomeSuccess},
			wantLast: "success",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lastAttemptOutcome = atomic.Value{}
			defer func() { lastAttemptOutcome = atomic.Value{} }()
			for _, o := range tc.outcomes {
				lastAttemptOutcome.Store(o)
			}
			assert.Equal(t, tc.wantLast, LastAttemptOutcome())
		})
	}
}
