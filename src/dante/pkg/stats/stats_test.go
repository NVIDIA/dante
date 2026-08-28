// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestProvider(t *testing.T) {
	provider := NewProvider()

	t.Run("Counter", func(t *testing.T) {
		testCounter(t, provider)
	})

	t.Run("Gauge", func(t *testing.T) {
		testGauge(t, provider)
	})

	t.Run("UpDownCounter", func(t *testing.T) {
		testUpDownCounter(t, provider)
	})

	t.Run("Histogram", func(t *testing.T) {
		testHistogram(t, provider)
	})

	t.Run("Export", func(t *testing.T) {
		testExport(t, provider)
	})
}

func testCounter(t *testing.T, provider Provider) {
	counter := provider.Counter("test_counter")
	ctx := context.Background()
	counter.Record(ctx, 1)
	counter.Record(ctx, 5, Attribute{Key: "test", Value: "value"})
}

func testGauge(t *testing.T, provider Provider) {
	gauge := provider.Gauge("test_gauge")

	ctx := context.Background()
	gauge.Record(ctx, 42)
	gauge.Record(ctx, 55.5, Attribute{Key: "test", Value: "value"})
}

func testUpDownCounter(t *testing.T, provider Provider) {
	upDownCounter := provider.UpDownCounter("test_updown_counter")

	ctx := context.Background()
	upDownCounter.Record(ctx, 10)
	upDownCounter.Record(ctx, -5, Attribute{Key: "test", Value: "value"})
}

func testHistogram(t *testing.T, provider Provider) {
	// Create a histogram with custom buckets
	histogram := provider.Histogram("test_histogram",
		WithDescription("Test histogram"),
		WithBuckets([]float64{1.0, 5.0, 10.0, 25.0, 50.0, 100.0}),
	)

	ctx := context.Background()
	// Record values that should fall into different buckets
	histogram.Record(ctx, 0.5)   // Below first bucket
	histogram.Record(ctx, 3.0)   // Between 1.0 and 5.0
	histogram.Record(ctx, 7.0)   // Between 5.0 and 10.0
	histogram.Record(ctx, 15.0)  // Between 10.0 and 25.0
	histogram.Record(ctx, 35.0)  // Between 25.0 and 50.0
	histogram.Record(ctx, 75.0)  // Between 50.0 and 100.0
	histogram.Record(ctx, 150.0) // Above last bucket

	output, err := provider.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "test_histogram" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find test_histogram metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "test_histogram", metric.Name)
	assert.Equal(t, "Test histogram", metric.Description)
	assert.Equal(t, "histogram", metric.Type)
	assert.DeepEqual(t, metric.Buckets, []string{"1", "5", "10", "25", "50", "100", "+Inf"})
	assert.Equal(t, uint64(7), metric.Count)    // Total number of recorded values
	assert.Equal(t, float64(285.5), metric.Sum) // Sum of all recorded values
	assert.Equal(t, 7, len(metric.Counts))      // Number of buckets (including overflow)

	// Verify min, max, and average
	assert.Assert(t, metric.Min == float64(0.5), "Min should be the smallest recorded value")
	assert.Assert(t, metric.Max == float64(150.0), "Max should be the largest recorded value")
	assert.Assert(t, metric.Avg == float64(285.5)/7, "Average should be sum/count")
}

func testExport(t *testing.T, provider Provider) {
	ctx := context.Background()

	// Create and use some metrics
	counter := provider.Counter("export_test_counter", WithDescription("A test counter"))
	counter.Record(ctx, 42, Attribute{Key: "service", Value: "api"})

	gauge := provider.Gauge("export_test_gauge", WithDescription("A test gauge"))
	gauge.Record(ctx, 123.45, Attribute{Key: "region", Value: "us-west"})

	upDownCounter := provider.UpDownCounter("export_test_updown", WithDescription("A test up/down counter"))
	upDownCounter.Record(ctx, 10)
	upDownCounter.Record(ctx, -5)

	jsonData, err := provider.Export(ctx)
	assert.NilError(t, err)

	t.Logf("Exported JSON: %s", jsonData)

	var data interface{}
	err = json.Unmarshal([]byte(jsonData), &data)
	assert.NilError(t, err)
}

func TestCounter(t *testing.T) {
	// Create a new provider for this test only
	p := NewProvider()
	ctx := context.Background()

	// Create a counter with a unique name
	counter := p.Counter("individual_test_counter", WithDescription("Test counter"))

	counter.Record(ctx, 1)
	counter.Record(ctx, 2)
	counter.Record(ctx, 3)

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "individual_test_counter" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find individual_test_counter metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "individual_test_counter", metric.Name)
	assert.Equal(t, "Test counter", metric.Description)
	assert.Equal(t, "counter", metric.Type)
	assert.Equal(t, float64(6), metric.Sum) // 1 + 2 + 3
}

func TestUpDownCounter(t *testing.T) {
	p := NewProvider()
	ctx := context.Background()

	counter := p.UpDownCounter("individual_test_updown", WithDescription("Test up-down counter"))

	counter.Record(ctx, 5)  // +5
	counter.Record(ctx, -2) // -2
	counter.Record(ctx, 3)  // +3

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "individual_test_updown" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find individual_test_updown metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "individual_test_updown", metric.Name)
	assert.Equal(t, "Test up-down counter", metric.Description)
	assert.Equal(t, "counter", metric.Type)
	assert.Equal(t, float64(6), metric.Sum) // 5 - 2 + 3
}

func TestGauge(t *testing.T) {
	p := NewProvider()
	ctx := context.Background()

	// Create a gauge with a unique name
	gauge := p.Gauge("individual_test_gauge", WithDescription("Test gauge"))

	// Record some values
	gauge.Record(ctx, 10)
	gauge.Record(ctx, 20)
	gauge.Record(ctx, 30)

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "individual_test_gauge" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find individual_test_gauge metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "individual_test_gauge", metric.Name)
	assert.Equal(t, "Test gauge", metric.Description)
	assert.Equal(t, "gauge", metric.Type)
	assert.Equal(t, float64(30), metric.Value) // Last recorded value
}

func TestExportPreservesMultipleDataPointsForSameMetric(t *testing.T) {
	ResetProvider()
	defer ResetProvider()

	p := NewProvider()
	ctx := context.Background()

	gauge := p.Gauge("multi_datapoint_gauge", WithDescription("Gauge with multiple attribute sets"))
	gauge.Record(ctx, 10, Attribute{Key: "task_occurrence", Value: 1}, Attribute{Key: "provider", Value: "ollama"})
	gauge.Record(ctx, 20, Attribute{Key: "task_occurrence", Value: 2}, Attribute{Key: "provider", Value: "vllm"})

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	valuesByProvider := map[string]float64{}
	for _, metric := range metrics {
		if metric.Name != "multi_datapoint_gauge" {
			continue
		}
		provider, _ := metric.Attributes["provider"].(string)
		valuesByProvider[provider] = metric.Value
	}

	assert.Equal(t, valuesByProvider["ollama"], float64(10))
	assert.Equal(t, valuesByProvider["vllm"], float64(20))
}

func TestOptions(t *testing.T) {
	provider := NewProvider()
	counterWithDesc := provider.Counter("counter.with.description", WithDescription("A test counter with description"))
	counterWithDesc.Record(context.Background(), 42)

	gaugeWithDesc := provider.Gauge("gauge.with.description", WithDescription("A test gauge with description"))
	gaugeWithDesc.Record(context.Background(), 3.14)

	upDownWithDesc := provider.UpDownCounter("updown.with.description", WithDescription("A test up-down counter with description"))
	upDownWithDesc.Record(context.Background(), 10)
}

func TestTrace(t *testing.T) {
	provider := NewProvider()
	ctx := context.Background()

	// Test with default buckets
	ctx1 := provider.StartTrace("default_trace")
	time.Sleep(10 * time.Millisecond)
	provider.StopTrace(ctx1)

	// Record another duration for the same trace
	ctx1 = provider.StartTrace("default_trace")
	time.Sleep(20 * time.Millisecond)
	provider.StopTrace(ctx1)

	// Test with custom buckets and unit
	ctx2 := provider.StartTrace("custom_trace",
		WithTraceBuckets([]float64{1.0, 5.0, 10.0, 50.0, 100.0}),
		WithTraceUnit("ms"),
	)
	time.Sleep(10 * time.Millisecond)
	provider.StopTrace(ctx2)

	// Record another duration for the custom trace
	ctx2 = provider.StartTrace("custom_trace",
		WithTraceBuckets([]float64{1.0, 5.0, 10.0, 50.0, 100.0}),
		WithTraceUnit("ms"),
	)
	time.Sleep(20 * time.Millisecond)
	provider.StopTrace(ctx2)

	output, err := provider.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	// Verify default trace
	var defaultMetric *metricOutput
	for _, m := range metrics {
		if m.Name == "default_trace_duration" {
			defaultMetric = &m
			break
		}
	}
	assert.Assert(t, defaultMetric != nil, "Could not find default_trace_duration metric")
	if defaultMetric != nil {
		assert.Equal(t, "histogram", defaultMetric.Type)
		assert.Equal(t, "ns", defaultMetric.Unit)
		assert.Equal(t, uint64(2), defaultMetric.Count) // Should have 2 recordings
		assert.Assert(t, defaultMetric.Sum > float64(0))
	}

	// Verify custom trace
	var customMetric *metricOutput
	for _, m := range metrics {
		if m.Name == "custom_trace_duration" {
			customMetric = &m
			break
		}
	}
	assert.Assert(t, customMetric != nil, "Could not find custom_trace_duration metric")
	if customMetric != nil {
		assert.Equal(t, "histogram", customMetric.Type)
		assert.Equal(t, "ms", customMetric.Unit)
		assert.DeepEqual(t, customMetric.Buckets, []string{"1", "5", "10", "50", "100", "+Inf"})
		assert.Equal(t, uint64(2), customMetric.Count) // Should have 2 recordings
		assert.Assert(t, customMetric.Sum > float64(0))
	}
}

func TestConcurrentRecord(t *testing.T) {
	// 1. Create an OTEL provider
	provider := NewProvider()
	ctx := context.Background()

	// Create a counter for the test
	counter := provider.Counter("concurrent_test_counter", WithDescription("Test concurrent recording"))

	// 2. Create 10 writer threads that block until a signal
	numThreads := 10
	startSignal := make(chan struct{})
	done := make(chan struct{}, numThreads)

	for i := 0; i < numThreads; i++ {
		go func(id int) {
			// Block until signal is received
			<-startSignal

			// 3. Call Record
			counter.Record(ctx, 1)

			// Signal completion
			done <- struct{}{}
		}(i)
	}

	// Release all threads simultaneously
	close(startSignal)

	// Wait for all threads to complete
	for i := 0; i < numThreads; i++ {
		<-done
	}

	// 4. Call provider.Export
	output, err := provider.Export(ctx)
	assert.NilError(t, err)

	// 5. Make sure all stats are present
	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "concurrent_test_counter" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find concurrent_test_counter metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "concurrent_test_counter", metric.Name)
	assert.Equal(t, "Test concurrent recording", metric.Description)
	assert.Equal(t, "counter", metric.Type)
	assert.Equal(t, float64(numThreads), metric.Sum, "Expected sum to be %d (all threads recorded)", numThreads)
}

func TestExportAfterShutdownUsesLastCollectedMetrics(t *testing.T) {
	ResetProvider()
	defer ResetProvider()

	p := NewProvider()
	ctx := context.Background()

	counter := p.Counter("post_shutdown_counter", WithDescription("Counter exported after shutdown"))
	counter.Record(ctx, 3, Attribute{Key: "phase", Value: "before_shutdown"})

	_, err := p.Export(ctx)
	assert.NilError(t, err)

	err = Shutdown(ctx)
	assert.NilError(t, err)

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "post_shutdown_counter" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find post_shutdown_counter metric after shutdown")
	if metric == nil {
		return
	}

	assert.Equal(t, "counter", metric.Type)
	assert.Equal(t, float64(3), metric.Sum)
}

func TestShutdownFlushesMetricsWithoutPriorExport(t *testing.T) {
	ResetProvider()
	defer ResetProvider()

	p := NewProvider()
	ctx := context.Background()

	counter := p.Counter("shutdown_flush_counter", WithDescription("Counter flushed during shutdown"))
	counter.Record(ctx, 5, Attribute{Key: "phase", Value: "before_shutdown"})

	err := Shutdown(ctx)
	assert.NilError(t, err)

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "shutdown_flush_counter" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find shutdown_flush_counter metric after shutdown")
	if metric == nil {
		return
	}

	assert.Equal(t, "counter", metric.Type)
	assert.Equal(t, float64(5), metric.Sum)
}

func TestExportSanitizesNonFiniteValues(t *testing.T) {
	ResetProvider()
	defer ResetProvider()

	p := NewProvider()
	ctx := context.Background()

	gauge := p.Gauge("non_finite_gauge", WithDescription("Gauge with NaN value"))
	gauge.Record(ctx, math.NaN(), Attribute{Key: "phase", Value: "nan"})

	output, err := p.Export(ctx)
	assert.NilError(t, err)

	var metrics []metricOutput
	err = json.Unmarshal([]byte(output), &metrics)
	assert.NilError(t, err)

	var metric *metricOutput
	for _, m := range metrics {
		if m.Name == "non_finite_gauge" {
			metric = &m
			break
		}
	}
	assert.Assert(t, metric != nil, "Could not find non_finite_gauge metric")
	if metric == nil {
		return
	}

	assert.Equal(t, "gauge", metric.Type)
	assert.Equal(t, float64(0), metric.Value)
}

func TestRestoreSnapshotMergesPersistedPrefixWithLiveMetrics(t *testing.T) {
	ResetProvider()
	assert.NilError(t, RestoreSnapshot(nil))
	defer func() {
		ResetProvider()
		assert.NilError(t, RestoreSnapshot(nil))
	}()

	restored := []metricOutput{
		{Name: "workflow_tasks", Type: "counter", Sum: 2, Attributes: map[string]interface{}{"result": "success"}},
		{Name: "task_duration", Type: "histogram", Sum: 4, Count: 2, Min: 1, Max: 3, Avg: 2, Buckets: []string{"1", "+Inf"}, Counts: []uint64{1, 1}},
		{Name: "latest_state", Type: "gauge", Value: 1},
	}
	raw, err := json.Marshal(restored)
	assert.NilError(t, err)
	assert.NilError(t, RestoreSnapshot(raw))

	ctx := context.Background()
	NewCounter("workflow_tasks").Record(ctx, 1, Attribute{Key: "result", Value: "success"})
	NewHistogram("task_duration", WithBuckets([]float64{1})).Record(ctx, 5)
	NewGauge("latest_state").Record(ctx, 7)

	output, err := Export(ctx)
	assert.NilError(t, err)
	var got []metricOutput
	assert.NilError(t, json.Unmarshal([]byte(output), &got))
	byName := map[string]metricOutput{}
	for _, metric := range got {
		byName[metric.Name] = metric
	}
	assert.Equal(t, byName["workflow_tasks"].Sum, float64(3))
	assert.Equal(t, byName["task_duration"].Sum, float64(9))
	assert.Equal(t, byName["task_duration"].Count, uint64(3))
	assert.Equal(t, byName["task_duration"].Min, float64(1))
	assert.Equal(t, byName["task_duration"].Max, float64(5))
	assert.Equal(t, byName["task_duration"].Avg, float64(3))
	assert.Equal(t, byName["latest_state"].Value, float64(7))
}
