// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otmetric "go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.21.0"
	"go.opentelemetry.io/otel/trace"
)

const (
	// DanteVersion should be updated with each release
	DanteVersion = "1.0.0"
)

// inMemoryExporter is a custom exporter that stores metrics for later export to JSON
type inMemoryExporter struct {
	mu      *sync.Mutex
	metrics *metricdata.ResourceMetrics
}

func (e *inMemoryExporter) Temporality(k metric.InstrumentKind) metricdata.Temporality {
	return metricdata.CumulativeTemporality
}

func (e *inMemoryExporter) Aggregation(k metric.InstrumentKind) metric.Aggregation {
	return metric.DefaultAggregationSelector(k)
}

func (e *inMemoryExporter) Export(ctx context.Context, metrics *metricdata.ResourceMetrics) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.metrics = metrics
	return nil
}

func (e *inMemoryExporter) GetMetrics() *metricdata.ResourceMetrics {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.metrics
}

func (e *inMemoryExporter) ForceFlush(ctx context.Context) error {
	return nil
}

// Shutdown is a no-op for this exporter
func (e *inMemoryExporter) Shutdown(ctx context.Context) error {
	return nil
}

type otelProvider struct {
	meter          otmetric.Meter
	tracer         trace.Tracer
	periodicReader *metric.PeriodicReader
	exporter       *inMemoryExporter
	mp             *metric.MeterProvider
	tp             *sdktrace.TracerProvider
	otlpConfig     *OTLPConfig
	shutdown       atomic.Bool
}

func newOtelProvider(opts ...Option) Provider {
	return newOtelProviderWithConfig(nil, opts...)
}

func newOtelProviderWithConfig(otlpConfig *OTLPConfig, opts ...Option) Provider {
	ctx := context.Background()

	// Create an in-memory exporter (always enabled for Export() function)
	exporter := &inMemoryExporter{
		mu: new(sync.Mutex),
	}

	// Create a reader that will collect metrics on demand
	reader := metric.NewPeriodicReader(exporter)

	// Create a resource with comprehensive attributes following OpenTelemetry semantic conventions
	resourceAttrs := []attribute.KeyValue{
		semconv.ServiceName("dante"),
		semconv.ServiceVersion(DanteVersion),
		semconv.ProcessPID(os.Getpid()),
		semconv.ProcessExecutableName("dante"),
	}

	res := resource.NewWithAttributes(
		semconv.SchemaURL,
		resourceAttrs...,
	)

	// Collect all metric readers
	metricReaders := []metric.Reader{reader}

	// Add OTLP metric exporter if configured
	if otlpConfig != nil && otlpConfig.Metrics.Enabled {
		metricExporter, err := createMetricExporter(ctx, otlpConfig.Metrics)
		if err != nil {
			log.Warn(fmt.Sprintf("Failed to create OTLP metric exporter: %v", err))
		} else if metricExporter != nil {
			otlpReader := metric.NewPeriodicReader(metricExporter)
			metricReaders = append(metricReaders, otlpReader)
			log.Info(fmt.Sprintf("OTLP metric exporter enabled: %s (%s)", otlpConfig.Metrics.Endpoint, otlpConfig.Metrics.Protocol))
		}
	}

	// Create a meter provider with all readers
	mpOpts := []metric.Option{metric.WithResource(res)}
	for _, r := range metricReaders {
		mpOpts = append(mpOpts, metric.WithReader(r))
	}
	mp := metric.NewMeterProvider(mpOpts...)

	// Set the global meter provider to our custom one
	otel.SetMeterProvider(mp)

	// Get a meter from the provider
	meter := mp.Meter("dante.stats")

	// Create TracerProvider if OTLP trace exporter is configured
	var tp *sdktrace.TracerProvider
	var tracer trace.Tracer
	if otlpConfig != nil && otlpConfig.Traces.Enabled {
		traceExporter, err := createTraceExporter(ctx, otlpConfig.Traces)
		if err != nil {
			log.Warn(fmt.Sprintf("Failed to create OTLP trace exporter: %v", err))
		} else if traceExporter != nil {
			tp = sdktrace.NewTracerProvider(
				sdktrace.WithBatcher(traceExporter),
				sdktrace.WithResource(res),
			)
			otel.SetTracerProvider(tp)
			tracer = tp.Tracer("dante.stats")
			log.Info(fmt.Sprintf("OTLP trace exporter enabled: %s (%s)", otlpConfig.Traces.Endpoint, otlpConfig.Traces.Protocol))
		}
	}

	// If no tracer was created, use a noop tracer
	if tracer == nil {
		tracer = otel.Tracer("dante.stats")
	}

	return &otelProvider{
		meter:          meter,
		tracer:         tracer,
		periodicReader: reader,
		exporter:       exporter,
		mp:             mp,
		tp:             tp,
		otlpConfig:     otlpConfig,
	}
}

func extractDescription(opts []Option) string {
	for _, opt := range opts {
		if desc, ok := opt.(Description); ok {
			return desc.Value
		}
	}
	return ""
}

func extractUnits(opts []Option) string {
	for _, opt := range opts {
		if desc, ok := opt.(Unit); ok {
			return desc.Value
		}
	}
	return ""
}

func extractBuckets(opts []Option) []float64 {
	for _, opt := range opts {
		if buckets, ok := opt.(Buckets); ok {
			return buckets.Values
		}
	}
	return nil
}

func extractTraceOptions(opts []Option) (buckets []float64, unit string) {
	for _, opt := range opts {
		switch o := opt.(type) {
		case TraceBuckets:
			buckets = o.Values
		case TraceUnit:
			unit = o.Value
		}
	}
	return
}

func (p *otelProvider) Counter(name string, opts ...Option) Counter {
	description := extractDescription(opts)

	counterOptions := []otmetric.Int64CounterOption{}
	if description != "" {
		counterOptions = append(counterOptions, otmetric.WithDescription(description))
	}

	counter, err := p.meter.Int64Counter(name, counterOptions...)
	if err != nil {
		// Log error and return a no-op implementation
		log.Warn(fmt.Sprintf("Failed to create counter %s: %v", name, err))
		return &noopCounter{}
	}
	return &otelCounter{
		counter: counter,
	}
}

func (p *otelProvider) Gauge(name string, opts ...Option) Gauge {
	description := extractDescription(opts)
	units := extractUnits(opts)

	gaugeOptions := []otmetric.Float64GaugeOption{}

	if description != "" {
		gaugeOptions = append(gaugeOptions, otmetric.WithDescription(description))
	}
	if units != "" {
		gaugeOptions = append(gaugeOptions, otmetric.WithUnit(units))
	}

	gauge, err := p.meter.Float64Gauge(name, gaugeOptions...)
	if err != nil {
		// Log error and return a no-op implementation
		log.Warn(fmt.Sprintf("Failed to create gauge %s: %v", name, err))
		return &noopGauge{}
	}

	return &otelGauge{
		gauge: gauge,
		name:  name,
	}
}

func (p *otelProvider) UpDownCounter(name string, opts ...Option) UpDownCounter {
	description := extractDescription(opts)

	counterOptions := []otmetric.Int64UpDownCounterOption{}
	if description != "" {
		counterOptions = append(counterOptions, otmetric.WithDescription(description))
	}

	counter, err := p.meter.Int64UpDownCounter(name, counterOptions...)
	if err != nil {
		// Log error and return a no-op implementation
		log.Warn(fmt.Sprintf("Failed to create up-down counter %s: %v", name, err))
		return &noopUpDownCounter{}
	}
	return &otelUpDownCounter{
		counter: counter,
	}
}

func (p *otelProvider) StartTrace(name string, opts ...Option) context.Context {
	traceData := TraceData{
		StartTime: time.Now(),
		Name:      name,
		Opts:      opts,
	}
	return context.WithValue(context.Background(), traceContextKey{}, traceData)
}

func (p *otelProvider) StopTrace(ctx context.Context, attrs ...Attribute) {
	// Get trace data from context
	traceValue := ctx.Value(traceContextKey{})
	if traceValue == nil {
		log.Warn("StopTrace called without a valid trace context")
		return
	}

	traceData, ok := traceValue.(TraceData)
	if !ok {
		log.Warn("StopTrace called with an invalid trace context")
		return
	}

	duration := time.Since(traceData.StartTime).Nanoseconds()

	buckets, unit := extractTraceOptions(traceData.Opts)
	if unit == "" {
		unit = "ns" // Default to nanoseconds if not specified
	}

	// Convert duration to the specified unit
	var convertedDuration float64
	switch unit {
	case "us":
		convertedDuration = float64(duration) / 1000.0
	case "ms":
		convertedDuration = float64(duration) / 1000000.0
	case "s":
		convertedDuration = float64(duration) / 1000000000.0
	default:
		convertedDuration = float64(duration)
	}

	histogramOptions := []otmetric.Float64HistogramOption{
		otmetric.WithDescription("Duration of " + traceData.Name),
		otmetric.WithUnit(unit),
	}

	// Add custom buckets if provided, otherwise use default buckets
	if len(buckets) > 0 {
		histogramOptions = append(histogramOptions, otmetric.WithExplicitBucketBoundaries(buckets...))
	} else {
		// Base bucket boundaries in nanoseconds
		baseBuckets := []float64{
			1e6,   // 1ms
			5e6,   // 5ms
			10e6,  // 10ms
			50e6,  // 50ms
			100e6, // 100ms
			500e6, // 500ms
			1e9,   // 1s
			5e9,   // 5s
			10e9,  // 10s
		}

		// Scale factor based on unit
		var scale float64
		switch unit {
		case "us":
			scale = 1e3 // Convert ns to us
		case "ms":
			scale = 1e6 // Convert ns to ms
		case "s":
			scale = 1e9 // Convert ns to s
		default:
			scale = 1 // Keep in ns
		}

		// Scale the bucket boundaries
		defaultBuckets := make([]float64, len(baseBuckets))
		for i, bucket := range baseBuckets {
			defaultBuckets[i] = bucket / scale
		}
		histogramOptions = append(histogramOptions, otmetric.WithExplicitBucketBoundaries(defaultBuckets...))
	}

	histogram, err := p.meter.Float64Histogram(traceData.Name+"_duration", histogramOptions...)
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to create histogram for trace %s: %v", traceData.Name, err))
		return
	}

	// Merge context attributes with trace attributes and provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, traceData.Attrs...)
	allAttrs = append(allAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	histogram.Record(ctx, convertedDuration, otmetric.WithAttributes(otelAttrs...))
}

func (p *otelProvider) Histogram(name string, opts ...Option) Histogram {
	description := extractDescription(opts)
	units := extractUnits(opts)
	buckets := extractBuckets(opts)

	histogramOptions := []otmetric.Float64HistogramOption{}
	if description != "" {
		histogramOptions = append(histogramOptions, otmetric.WithDescription(description))
	}
	if units != "" {
		histogramOptions = append(histogramOptions, otmetric.WithUnit(units))
	}

	if len(buckets) > 0 {
		histogramOptions = append(histogramOptions, otmetric.WithExplicitBucketBoundaries(buckets...))
	}

	histogram, err := p.meter.Float64Histogram(name, histogramOptions...)
	if err != nil {
		log.Warn(fmt.Sprintf("Failed to create histogram %s: %v", name, err))
		return &noopHistogram{}
	}

	return &otelHistogram{
		histogram: histogram,
		name:      name,
	}
}

type metricOutput struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Unit        string                 `json:"unit"`
	Type        string                 `json:"type"`
	Sum         float64                `json:"sum"`
	Value       float64                `json:"value"`
	Attributes  map[string]interface{} `json:"attributes"`
	Buckets     []string               `json:"buckets"`
	Counts      []uint64               `json:"counts"`
	Count       uint64                 `json:"count"`
	Min         float64                `json:"min"`
	Max         float64                `json:"max"`
	Avg         float64                `json:"avg"`
}

func convertOtelAttributes(attrs attribute.Set) map[string]interface{} {
	if attrs.Len() == 0 {
		return nil
	}

	result := make(map[string]interface{})
	iter := attrs.Iter()
	for iter.Next() {
		kv := iter.Attribute()
		switch kv.Value.Type() {
		case attribute.STRING:
			result[string(kv.Key)] = kv.Value.AsString()
		case attribute.INT64:
			result[string(kv.Key)] = kv.Value.AsInt64()
		case attribute.FLOAT64:
			result[string(kv.Key)] = sanitizeAttributeFloat(string(kv.Key), kv.Value.AsFloat64())
		case attribute.BOOL:
			result[string(kv.Key)] = kv.Value.AsBool()
		default:
			result[string(kv.Key)] = kv.Value.Emit()
		}
	}
	return result
}

func (p *otelProvider) Export(ctx context.Context) (string, error) {
	if p.periodicReader != nil && !p.shutdown.Load() {
		if err := p.periodicReader.ForceFlush(ctx); err != nil {
			metrics := p.exporter.GetMetrics()
			if metrics == nil {
				return "[]", nil
			}
			log.Warn(fmt.Sprintf("Failed to force-flush metrics, exporting last collected metrics instead: %v", err))
			return marshalMetrics(metrics)
		}
	}

	metrics := p.exporter.GetMetrics()
	if metrics == nil {
		return "[]", nil
	}

	return marshalMetrics(metrics)
}

func marshalMetrics(metrics *metricdata.ResourceMetrics) (string, error) {
	if metrics == nil {
		return "[]", nil
	}

	var result []metricOutput

	for _, scope := range metrics.ScopeMetrics {
		for _, m := range scope.Metrics {
			base := metricOutput{
				Name:        m.Name,
				Description: m.Description,
				Unit:        string(m.Unit),
			}

			switch data := m.Data.(type) {
			case metricdata.Sum[float64]:
				for _, dp := range data.DataPoints {
					out := base
					out.Type = "counter"
					out.Sum = dp.Value
					out.Attributes = convertOtelAttributes(dp.Attributes)
					sanitizeMetricOutput(&out)
					result = append(result, out)
				}
			case metricdata.Sum[int64]:
				for _, dp := range data.DataPoints {
					out := base
					out.Type = "counter"
					out.Sum = float64(dp.Value)
					out.Attributes = convertOtelAttributes(dp.Attributes)
					sanitizeMetricOutput(&out)
					result = append(result, out)
				}
			case metricdata.Gauge[float64]:
				for _, dp := range data.DataPoints {
					out := base
					out.Type = "gauge"
					out.Value = dp.Value
					out.Attributes = convertOtelAttributes(dp.Attributes)
					sanitizeMetricOutput(&out)
					result = append(result, out)
				}
			case metricdata.Histogram[float64]:
				for _, dp := range data.DataPoints {
					out := base
					out.Type = "histogram"
					out.Sum = dp.Sum
					out.Count = dp.Count

					buckets := make([]string, len(dp.Bounds)+1)
					for i, b := range dp.Bounds {
						buckets[i] = fmt.Sprintf("%g", b)
					}
					buckets[len(dp.Bounds)] = "+Inf"
					out.Buckets = buckets

					out.Counts = dp.BucketCounts
					out.Attributes = convertOtelAttributes(dp.Attributes)

					if dp.Count > 0 {
						if min, ok := dp.Min.Value(); ok {
							out.Min = min
						}
						if max, ok := dp.Max.Value(); ok {
							out.Max = max
						}
						out.Avg = dp.Sum / float64(dp.Count)
					}

					sanitizeMetricOutput(&out)
					result = append(result, out)
				}
			default:
				out := base
				sanitizeMetricOutput(&out)
				result = append(result, out)
			}
		}
	}

	jsonData, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal metrics to JSON: %w", err)
	}

	return string(jsonData), nil
}

func sanitizeMetricOutput(out *metricOutput) {
	if out == nil {
		return
	}
	out.Sum = sanitizeMetricFloat(out.Name, "sum", out.Sum)
	out.Value = sanitizeMetricFloat(out.Name, "value", out.Value)
	out.Min = sanitizeMetricFloat(out.Name, "min", out.Min)
	out.Max = sanitizeMetricFloat(out.Name, "max", out.Max)
	out.Avg = sanitizeMetricFloat(out.Name, "avg", out.Avg)
	for key, value := range out.Attributes {
		floatValue, ok := value.(float64)
		if !ok {
			continue
		}
		out.Attributes[key] = sanitizeAttributeFloat(key, floatValue)
	}
}

func sanitizeMetricFloat(metricName, field string, value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		log.Warn(fmt.Sprintf("Replacing non-finite metric value during stats export: metric=%s field=%s value=%v", metricName, field, value))
		return 0
	}
	return value
}

func sanitizeAttributeFloat(key string, value float64) any {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		log.Warn(fmt.Sprintf("Replacing non-finite metric attribute during stats export: key=%s value=%v", key, value))
		return fmt.Sprintf("%v", value)
	}
	return value
}

type otelCounter struct {
	counter otmetric.Int64Counter
}

func (c *otelCounter) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Merge context attributes with provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	c.counter.Add(ctx, int64(value), otmetric.WithAttributes(otelAttrs...))
}

type otelGauge struct {
	gauge otmetric.Float64Gauge
	name  string
}

func (g *otelGauge) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Merge context attributes with provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	g.gauge.Record(ctx, value, otmetric.WithAttributes(otelAttrs...))
}

type otelUpDownCounter struct {
	counter otmetric.Int64UpDownCounter
}

func (c *otelUpDownCounter) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Merge context attributes with provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	c.counter.Add(ctx, int64(value), otmetric.WithAttributes(otelAttrs...))
}

type noopCounter struct{}

func (c *noopCounter) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Do nothing
}

type noopGauge struct{}

func (g *noopGauge) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Do nothing
}

type noopUpDownCounter struct{}

func (c *noopUpDownCounter) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Do nothing
}

func convertAttributes(attrs []Attribute) []attribute.KeyValue {
	if len(attrs) == 0 {
		return nil
	}

	otelAttrs := make([]attribute.KeyValue, 0, len(attrs))
	for _, attr := range attrs {
		// Skip attributes with empty keys to prevent Prometheus export errors
		if attr.Key == "" {
			log.Warn(fmt.Sprintf("Skipping attribute with empty key (value: %v)", attr.Value))
			continue
		}

		switch v := attr.Value.(type) {
		case string:
			otelAttrs = append(otelAttrs, attribute.String(attr.Key, v))
		case int:
			otelAttrs = append(otelAttrs, attribute.Int(attr.Key, v))
		case int64:
			otelAttrs = append(otelAttrs, attribute.Int64(attr.Key, v))
		case float64:
			otelAttrs = append(otelAttrs, attribute.Float64(attr.Key, v))
		case bool:
			otelAttrs = append(otelAttrs, attribute.Bool(attr.Key, v))
		default:
			// Convert anything else to string
			otelAttrs = append(otelAttrs, attribute.String(attr.Key, fmt.Sprintf("%v", v)))
		}
	}

	return otelAttrs
}

type otelHistogram struct {
	histogram otmetric.Float64Histogram
	name      string
}

func (h *otelHistogram) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Merge context attributes with provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	h.histogram.Record(ctx, value, otmetric.WithAttributes(otelAttrs...))
}

type noopHistogram struct{}

func (h *noopHistogram) Record(ctx context.Context, value float64, attrs ...Attribute) {
	// Do nothing
}

// StartSpan creates a new span for distributed tracing
func (p *otelProvider) StartSpan(ctx context.Context, name string, attrs ...Attribute) (context.Context, Span) {
	// Merge context attributes with provided attributes
	contextAttrs := extractContextAttributes(ctx)
	allAttrs := append(contextAttrs, attrs...)
	otelAttrs := convertAttributes(allAttrs)
	ctx, span := p.tracer.Start(ctx, name, trace.WithAttributes(otelAttrs...))
	return ctx, &otelSpan{span: span}
}

// Shutdown gracefully shuts down the provider, flushing any pending telemetry data
func (p *otelProvider) Shutdown(ctx context.Context) error {
	// Shutdown can be reached from normal workflow teardown and from tests that
	// export stats after teardown. Make it idempotent so a second caller cannot
	// flush/shutdown an already-closed OTEL reader and mask the original result.
	if !p.shutdown.CompareAndSwap(false, true) {
		return nil
	}

	var errs []error

	if p.periodicReader != nil {
		// ForceFlush captures metrics recorded shortly before shutdown, even
		// when no periodic collection tick has happened yet. This keeps
		// stats.json complete for short-lived workflows and does not change the
		// task execution path.
		if err := p.periodicReader.ForceFlush(ctx); err != nil {
			errs = append(errs, fmt.Errorf("failed to force-flush metric reader: %w", err))
		}
	}

	// Shutdown meter provider
	if p.mp != nil {
		if err := p.mp.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("failed to shutdown meter provider: %w", err))
		}
	}

	// Shutdown tracer provider
	if p.tp != nil {
		if err := p.tp.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("failed to shutdown tracer provider: %w", err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("shutdown errors: %v", errs)
	}
	return nil
}

type otelSpan struct {
	span trace.Span
}

func (s *otelSpan) End(attrs ...Attribute) {
	if len(attrs) > 0 {
		otelAttrs := convertAttributes(attrs)
		s.span.SetAttributes(otelAttrs...)
	}
	s.span.End()
}

func (s *otelSpan) AddEvent(name string, attrs ...Attribute) {
	otelAttrs := convertAttributes(attrs)
	s.span.AddEvent(name, trace.WithAttributes(otelAttrs...))
}

func (s *otelSpan) SetAttributes(attrs ...Attribute) {
	otelAttrs := convertAttributes(attrs)
	s.span.SetAttributes(otelAttrs...)
}

func (s *otelSpan) RecordError(err error, attrs ...Attribute) {
	otelAttrs := convertAttributes(attrs)
	s.span.RecordError(err, trace.WithAttributes(otelAttrs...))
}
