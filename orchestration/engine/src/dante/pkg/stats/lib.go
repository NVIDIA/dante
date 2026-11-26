// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stats provides a metrics interface with implementations
package stats

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
)

var (
	defaultProviderOnce sync.Once
	defaultProvider     Provider
	providerMutex       sync.Mutex

	// Global attributes applied to all metrics
	globalAttrs struct {
		sync.RWMutex
		attrs map[string]string
	}
	restoredMetricsMu sync.RWMutex
	restoredMetrics   []metricOutput
)

func init() {
	globalAttrs.attrs = make(map[string]string)
}

// Provider represents a metrics provider
type Provider interface {
	Counter(name string, opts ...Option) Counter
	Gauge(name string, opts ...Option) Gauge
	UpDownCounter(name string, opts ...Option) UpDownCounter
	Histogram(name string, opts ...Option) Histogram
	Export(ctx context.Context) (string, error)
	StartTrace(name string, opts ...Option) context.Context
	StopTrace(ctx context.Context, attrs ...Attribute)
	StartSpan(ctx context.Context, name string, attrs ...Attribute) (context.Context, Span)
}

// Span represents an active trace span
type Span interface {
	End(attrs ...Attribute)
	AddEvent(name string, attrs ...Attribute)
	SetAttributes(attrs ...Attribute)
	RecordError(err error, attrs ...Attribute)
}

// Counter is a synchronous instrument that records increasing values
type Counter interface {
	Record(ctx context.Context, value float64, attrs ...Attribute)
}

// Gauge is a synchronous instrument that records current values
type Gauge interface {
	Record(ctx context.Context, value float64, attrs ...Attribute)
}

// UpDownCounter is a synchronous instrument that records values that can increase and decrease
type UpDownCounter interface {
	Record(ctx context.Context, value float64, attrs ...Attribute)
}

// Histogram is a synchronous instrument that records a distribution of values
type Histogram interface {
	Record(ctx context.Context, value float64, attrs ...Attribute)
}

type Option interface{}

// WithDescription creates an option to set a description for an instrument
func WithDescription(desc string) Option {
	return Description{Value: desc}
}

// Description is an option for setting a metric's description
type Description struct {
	Value string
}

// WithUnits creates a way to set the unit on a gauge resource
func WithUnits(unit string) Option {
	return Unit{Value: unit}
}

type Unit struct {
	Value string
}

// WithBuckets creates an option to set custom bucket boundaries for a histogram
func WithBuckets(buckets []float64) Option {
	return Buckets{Values: buckets}
}

// Buckets is an option for setting histogram bucket boundaries
type Buckets struct {
	Values []float64
}

// WithTraceBuckets creates an option to set custom bucket boundaries for a trace histogram
func WithTraceBuckets(buckets []float64) Option {
	return TraceBuckets{Values: buckets}
}

// TraceBuckets is an option for setting trace histogram bucket boundaries
type TraceBuckets struct {
	Values []float64
}

// WithTraceUnit creates an option to set the unit for trace duration
func WithTraceUnit(unit string) Option {
	return TraceUnit{Value: unit}
}

// TraceUnit is an option for setting trace duration unit
type TraceUnit struct {
	Value string
}

type Attribute struct {
	Key   string
	Value any
}

// TraceContextKey is the type for the context key used for tracing
type traceContextKey struct{}

// TraceData holds trace start time and name
type TraceData struct {
	StartTime time.Time
	Name      string
	Attrs     []Attribute
	Opts      []Option
}

// DefaultProvider gets or creates the default provider.
func DefaultProvider() Provider {
	defaultProviderOnce.Do(func() {
		defaultProvider = newOtelProvider()
	})
	return defaultProvider
}

func NewProvider(opts ...Option) Provider {
	return DefaultProvider()
}

// InitProviderWithOTLPConfig initializes the default provider with OTLP configuration
// This should be called once at application startup before using any metrics/tracing
func InitProviderWithOTLPConfig(config *OTLPConfig) {
	providerMutex.Lock()
	defer providerMutex.Unlock()

	if defaultProvider != nil {
		if p, ok := defaultProvider.(*otelProvider); ok && p.otlpConfig == nil && config != nil {
			log.Warn("Stats provider initialized before OTLP config. Use lazy initialization for package-level metrics.")
		}
		return
	}

	defaultProviderOnce.Do(func() {
		defaultProvider = newOtelProviderWithConfig(config)
	})
}

// ResetProvider resets the default provider (useful for testing)
func ResetProvider() {
	defaultProviderOnce = sync.Once{}
	defaultProvider = nil
}

// SetGlobalAttribute sets a global attribute that will be added to all metrics
func SetGlobalAttribute(key, value string) {
	// Skip attributes with empty keys
	if key == "" {
		log.Warn(fmt.Sprintf("Attempted to set global attribute with empty key (value: %s)", value))
		return
	}
	globalAttrs.Lock()
	defer globalAttrs.Unlock()
	globalAttrs.attrs[key] = value
}

// DeleteGlobalAttribute removes a global attribute
func DeleteGlobalAttribute(key string) {
	globalAttrs.Lock()
	defer globalAttrs.Unlock()
	delete(globalAttrs.attrs, key)
}

// ClearGlobalAttributes removes all global attributes
func ClearGlobalAttributes() {
	globalAttrs.Lock()
	defer globalAttrs.Unlock()
	globalAttrs.attrs = make(map[string]string)
}

// SnapshotGlobalAttributes returns a copy of the attributes that must survive
// a process restart for later task metrics to retain the same labels.
func SnapshotGlobalAttributes() map[string]string {
	globalAttrs.RLock()
	defer globalAttrs.RUnlock()
	out := make(map[string]string, len(globalAttrs.attrs))
	for key, value := range globalAttrs.attrs {
		out[key] = value
	}
	return out
}

// RestoreGlobalAttributes replaces global metric attributes with a checkpoint
// snapshot.
func RestoreGlobalAttributes(attrs map[string]string) {
	globalAttrs.Lock()
	defer globalAttrs.Unlock()
	globalAttrs.attrs = make(map[string]string, len(attrs))
	for key, value := range attrs {
		globalAttrs.attrs[key] = value
	}
}

func NewCounter(name string, opts ...Option) Counter {
	return DefaultProvider().Counter(name, opts...)
}

func NewGauge(name string, opts ...Option) Gauge {
	return DefaultProvider().Gauge(name, opts...)
}

func NewUpDownCounter(name string, opts ...Option) UpDownCounter {
	return DefaultProvider().UpDownCounter(name, opts...)
}

func NewHistogram(name string, opts ...Option) Histogram {
	return DefaultProvider().Histogram(name, opts...)
}

func Export(ctx context.Context) (string, error) {
	current, err := DefaultProvider().Export(ctx)
	if err != nil {
		return "", err
	}
	restoredMetricsMu.RLock()
	restored := append([]metricOutput(nil), restoredMetrics...)
	restoredMetricsMu.RUnlock()
	if len(restored) == 0 {
		raw, err := secrets.JSON([]byte(current))
		return string(raw), err
	}
	var live []metricOutput
	if err := json.Unmarshal([]byte(current), &live); err != nil {
		return "", fmt.Errorf("failed to parse live metric snapshot: %w", err)
	}
	merged := mergeMetricOutputs(restored, live)
	raw, err := json.MarshalIndent(secrets.Copy(merged), "", "  ")
	if err != nil {
		return "", fmt.Errorf("failed to marshal merged metric snapshot: %w", err)
	}
	return string(raw), nil
}

// RestoreSnapshot replaces the persisted metric prefix used by Export. Live
// metrics recorded after resume are merged with this prefix.
func RestoreSnapshot(content []byte) error {
	var restored []metricOutput
	if len(strings.TrimSpace(string(content))) != 0 {
		if err := json.Unmarshal(content, &restored); err != nil {
			return fmt.Errorf("failed to parse checkpoint metric snapshot: %w", err)
		}
	}
	restoredMetricsMu.Lock()
	restoredMetrics = restored
	restoredMetricsMu.Unlock()
	return nil
}

func mergeMetricOutputs(restored, live []metricOutput) []metricOutput {
	out := append([]metricOutput(nil), restored...)
	indices := make(map[string]int, len(out))
	for index := range out {
		indices[metricIdentity(out[index])] = index
	}
	for _, metric := range live {
		key := metricIdentity(metric)
		index, ok := indices[key]
		if !ok {
			indices[key] = len(out)
			out = append(out, metric)
			continue
		}
		switch metric.Type {
		case "counter":
			out[index].Sum += metric.Sum
		case "histogram":
			previous := out[index]
			out[index].Sum += metric.Sum
			out[index].Count += metric.Count
			for bucketIndex := range metric.Counts {
				if bucketIndex < len(out[index].Counts) {
					out[index].Counts[bucketIndex] += metric.Counts[bucketIndex]
				}
			}
			if previous.Count == 0 || (metric.Count > 0 && metric.Min < previous.Min) {
				out[index].Min = metric.Min
			}
			if previous.Count == 0 || (metric.Count > 0 && metric.Max > previous.Max) {
				out[index].Max = metric.Max
			}
			if out[index].Count > 0 {
				out[index].Avg = out[index].Sum / float64(out[index].Count)
			}
		default:
			out[index] = metric
		}
	}
	return out
}

func metricIdentity(metric metricOutput) string {
	attrs, _ := json.Marshal(metric.Attributes)
	buckets, _ := json.Marshal(metric.Buckets)
	return metric.Name + "\x00" + metric.Type + "\x00" + metric.Unit + "\x00" + string(attrs) + "\x00" + string(buckets)
}

// StartTrace creates a new trace with a start time and returns a context containing the trace data
func StartTrace(name string, opts ...Option) context.Context {
	return DefaultProvider().StartTrace(name, opts...)
}

// StopTrace stops a trace, calculates the duration, and records it as a histogram
func StopTrace(ctx context.Context, attrs ...Attribute) {
	DefaultProvider().StopTrace(ctx, attrs...)
}

// StartSpan creates a new span for distributed tracing (sent to OTLP trace exporter)
func StartSpan(ctx context.Context, name string, attrs ...Attribute) (context.Context, Span) {
	return DefaultProvider().StartSpan(ctx, name, attrs...)
}

// Shutdown gracefully shuts down the stats provider, flushing any pending data
func Shutdown(ctx context.Context) error {
	if p, ok := defaultProvider.(*otelProvider); ok {
		return p.Shutdown(ctx)
	}
	return nil
}

// contextKey is the type for context keys used in stats package
type contextKey string

const (
	workflowNameKey contextKey = "workflow_name"
	taskNameKey     contextKey = "task_name"
	environmentKey  contextKey = "environment"
)

// ContextWithWorkflowInfo adds workflow information to context for automatic attribute injection
func ContextWithWorkflowInfo(ctx context.Context, workflowName, taskName, environment string) context.Context {
	ctx = context.WithValue(ctx, workflowNameKey, workflowName)
	ctx = context.WithValue(ctx, taskNameKey, taskName)
	ctx = context.WithValue(ctx, environmentKey, environment)
	return ctx
}

// extractContextAttributes extracts workflow info from context and global attributes
func extractContextAttributes(ctx context.Context) []Attribute {
	attrs := []Attribute{}

	// Extract from context
	if workflow, ok := ctx.Value(workflowNameKey).(string); ok && workflow != "" {
		attrs = append(attrs, Attribute{Key: "workflow.name", Value: workflow})
	}
	if task, ok := ctx.Value(taskNameKey).(string); ok && task != "" {
		attrs = append(attrs, Attribute{Key: "task.name", Value: task})
	}
	if env, ok := ctx.Value(environmentKey).(string); ok && env != "" {
		attrs = append(attrs, Attribute{Key: "deployment.environment", Value: env})
	}

	// Add global attributes (applied to all metrics)
	globalAttrs.RLock()
	for key, value := range globalAttrs.attrs {
		attrs = append(attrs, Attribute{Key: key, Value: value})
	}
	globalAttrs.RUnlock()

	return attrs
}
