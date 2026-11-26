// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"context"
	"testing"
	"time"
)

// Test that existing histogram-based trace API works
func TestExistingTraceAPI(t *testing.T) {
	// Test without OTLP config (default behavior)
	ctx := StartTrace("test_operation", WithDescription("Test operation"), WithTraceUnit("ms"))
	time.Sleep(10 * time.Millisecond)
	StopTrace(ctx, Attribute{Key: "status", Value: "success"})

	// Verify metrics can be exported
	exported, err := Export(context.Background())
	if err != nil {
		t.Fatalf("Failed to export metrics: %v", err)
	}
	if exported == "" {
		t.Error("Expected non-empty export result")
	}
}

// Test new Span-based API
func TestNewSpanAPI(t *testing.T) {
	ctx := context.Background()

	// Create a span
	_, span := StartSpan(ctx, "test_span", Attribute{Key: "operation", Value: "test"})

	// Add attributes
	span.SetAttributes(Attribute{Key: "user_id", Value: "123"})

	// Add event
	span.AddEvent("processing_started", Attribute{Key: "items", Value: 100})

	// Simulate work
	time.Sleep(10 * time.Millisecond)

	// End span
	span.End(Attribute{Key: "result", Value: "success"})
}

// Test that all metric types still work
func TestExistingMetricAPIs(t *testing.T) {
	ctx := context.Background()

	// Counter
	counter := NewCounter("test_counter", WithDescription("Test counter"))
	counter.Record(ctx, 1.0, Attribute{Key: "type", Value: "test"})

	// Gauge
	gauge := NewGauge("test_gauge", WithUnits("bytes"), WithDescription("Test gauge"))
	gauge.Record(ctx, 100.0, Attribute{Key: "type", Value: "test"})

	// UpDownCounter
	updown := NewUpDownCounter("test_updown", WithDescription("Test updown counter"))
	updown.Record(ctx, 5.0, Attribute{Key: "type", Value: "test"})

	// Histogram
	histogram := NewHistogram("integration_test_histogram",
		WithUnits("ms"),
		WithDescription("Test histogram"),
		WithBuckets([]float64{10, 50, 100, 500, 1000}))
	histogram.Record(ctx, 75.0, Attribute{Key: "type", Value: "test"})

	// Verify all metrics can be exported
	exported, err := Export(context.Background())
	if err != nil {
		t.Fatalf("Failed to export metrics: %v", err)
	}
	if exported == "" {
		t.Error("Expected non-empty export result")
	}
}
