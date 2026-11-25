// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package stats provides OpenTelemetry-based metrics and tracing for Dante.
//
// # OTLP Configuration in dante.yaml
//
// Add the following configuration to your dante.yaml to enable OTLP exporters:
//
//	global:
//	  otel-collector:
//	    metrics:
//	      enabled: true                 # Enable OTLP metrics exporter
//	      endpoint: "localhost:4317"    # OTLP collector endpoint (host:port)
//	      protocol: "grpc"              # Protocol: "grpc" (default) or "http"
//	      insecure: true                # Disable TLS verification (default: true)
//	      compression: "gzip"           # Compression: "gzip" (default) or "none"
//	      timeout: "10s"                # Request timeout (default: 10s)
//	      headers:                      # Optional authentication headers
//	        Authorization: "Bearer token"
//	    traces:
//	      enabled: true                 # Enable OTLP traces exporter
//	      endpoint: "localhost:4317"    # OTLP collector endpoint (host:port)
//	      protocol: "grpc"              # Protocol: "grpc" (default) or "http"
//	      insecure: true                # Disable TLS verification (default: true)
//	      compression: "gzip"           # Compression: "gzip" (default) or "none"
//	      timeout: "10s"                # Request timeout (default: 10s)
//	      headers:                      # Optional authentication headers
//	        Authorization: "Bearer token"
//
// # Protocol Options
//
// - gRPC (default): Uses port 4317 by default, more efficient
// - HTTP: Uses port 4318 by default, works better through proxies
//
// # Common Endpoints
//
// - Local OTLP Collector: "localhost:4317" (gRPC) or "localhost:4318" (HTTP)
// - Grafana Cloud: "otlp-gateway-{region}.grafana.net:443" with authentication headers
// - Datadog: "https://api.datadoghq.com" with API key in headers
// - New Relic: "otlp.nr-data.net:4317" with license key in headers
//
// # Usage Examples
//
// ## Metrics (existing API, backwards compatible):
//
//	counter := stats.NewCounter("requests_total")
//	counter.Record(ctx, 1.0, stats.Attribute{Key: "status", Value: "success"})
//
//	gauge := stats.NewGauge("cpu_usage", stats.WithUnits("percent"))
//	gauge.Record(ctx, 75.5)
//
//	// Histogram-based tracing (for duration metrics)
//	ctx := stats.StartTrace("operation", stats.WithTraceUnit("ms"))
//	// ... do work ...
//	stats.StopTrace(ctx, stats.Attribute{Key: "result", Value: "success"})
//
// ## Distributed Tracing (new Span API):
//
//	ctx, span := stats.StartSpan(ctx, "database_query",
//	    stats.Attribute{Key: "query_type", Value: "SELECT"})
//	defer span.End()
//
//	// Add events during execution
//	span.AddEvent("cache_miss")
//
//	// Update attributes
//	span.SetAttributes(stats.Attribute{Key: "rows_returned", Value: 100})
//
//	// Record errors
//	if err != nil {
//	    span.RecordError(err)
//	}
//
// # Resource Attributes
//
// The following attributes are automatically added to all metrics and traces:
//
//   - service.name: "dante"
//   - service.version: Dante version
//   - workflow.name: Current workflow name
//   - task.name: Current task name (if available)
//   - deployment.environment: nvcf, aks, eks, etc.
//
// Additional attributes can be added per metric/span using the Attribute type.
package stats

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// TasksOTLPCollectorConfig is imported from tasks package to avoid circular dependency
// This is the configuration structure used in dante.yaml
type TasksOTLPCollectorConfig struct {
	Metrics TasksOTLPExporterConfig
	Traces  TasksOTLPExporterConfig
}

type TasksOTLPExporterConfig struct {
	Enabled     bool
	Endpoint    string
	Protocol    string
	Headers     map[string]string
	Timeout     string
	Insecure    bool
	Compression string
}

// ConvertTasksConfigToOTLPConfig converts the tasks package config to stats package config
func ConvertTasksConfigToOTLPConfig(cfg TasksOTLPCollectorConfig) (*OTLPConfig, error) {
	metricTimeout, err := time.ParseDuration(cfg.Metrics.Timeout)
	if err != nil && cfg.Metrics.Timeout != "" {
		return nil, fmt.Errorf("invalid metrics timeout: %w", err)
	}
	if metricTimeout == 0 {
		metricTimeout = 10 * time.Second
	}

	traceTimeout, err := time.ParseDuration(cfg.Traces.Timeout)
	if err != nil && cfg.Traces.Timeout != "" {
		return nil, fmt.Errorf("invalid traces timeout: %w", err)
	}
	if traceTimeout == 0 {
		traceTimeout = 10 * time.Second
	}

	metricProtocol := Protocol(cfg.Metrics.Protocol)
	if metricProtocol == "" {
		metricProtocol = ProtocolGRPC
	}

	traceProtocol := Protocol(cfg.Traces.Protocol)
	if traceProtocol == "" {
		traceProtocol = ProtocolGRPC
	}

	return &OTLPConfig{
		Metrics: OTLPExporterConfig{
			Enabled:     cfg.Metrics.Enabled,
			Endpoint:    cfg.Metrics.Endpoint,
			Protocol:    metricProtocol,
			Headers:     cfg.Metrics.Headers,
			Timeout:     metricTimeout,
			Insecure:    cfg.Metrics.Insecure,
			Compression: cfg.Metrics.Compression,
		},
		Traces: OTLPExporterConfig{
			Enabled:     cfg.Traces.Enabled,
			Endpoint:    cfg.Traces.Endpoint,
			Protocol:    traceProtocol,
			Headers:     cfg.Traces.Headers,
			Timeout:     traceTimeout,
			Insecure:    cfg.Traces.Insecure,
			Compression: cfg.Traces.Compression,
		},
	}, nil
}

type Protocol string

const (
	ProtocolGRPC Protocol = "grpc"
	ProtocolHTTP Protocol = "http"
)

type OTLPExporterConfig struct {
	Enabled     bool              `yaml:"enabled" default:"false" helptext:"Enable OTLP exporter"`
	Endpoint    string            `yaml:"endpoint" default:"localhost:4317" helptext:"OTLP collector endpoint"`
	Protocol    Protocol          `yaml:"protocol" default:"grpc" helptext:"Protocol to use (grpc or http)"`
	Headers     map[string]string `yaml:"headers" helptext:"Additional headers to send with requests"`
	Timeout     time.Duration     `yaml:"timeout" default:"10s" helptext:"Timeout for exporter requests"`
	Insecure    bool              `yaml:"insecure" default:"true" helptext:"Disable TLS verification"`
	Compression string            `yaml:"compression" default:"gzip" helptext:"Compression algorithm (gzip or none)"`
}

type OTLPConfig struct {
	Metrics OTLPExporterConfig `yaml:"metrics" helptext:"OTLP metrics exporter configuration"`
	Traces  OTLPExporterConfig `yaml:"traces" helptext:"OTLP traces exporter configuration"`
}

func createMetricExporter(ctx context.Context, cfg OTLPExporterConfig) (metric.Exporter, error) {
	if !cfg.Enabled {
		return nil, nil
	}

	if cfg.Protocol == "" {
		cfg.Protocol = ProtocolGRPC
	}

	switch cfg.Protocol {
	case ProtocolGRPC:
		return createMetricGRPCExporter(ctx, cfg)
	case ProtocolHTTP:
		return createMetricHTTPExporter(ctx, cfg)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", cfg.Protocol)
	}
}

func createMetricGRPCExporter(ctx context.Context, cfg OTLPExporterConfig) (metric.Exporter, error) {
	opts := []otlpmetricgrpc.Option{
		otlpmetricgrpc.WithEndpoint(cfg.Endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlpmetricgrpc.WithInsecure())
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlpmetricgrpc.WithHeaders(cfg.Headers))
	}

	if cfg.Timeout > 0 {
		opts = append(opts, otlpmetricgrpc.WithTimeout(cfg.Timeout))
	}

	switch cfg.Compression {
	case "gzip":
		opts = append(opts, otlpmetricgrpc.WithCompressor("gzip"))
	case "none", "":
		// No compression
	default:
		return nil, fmt.Errorf("unsupported compression: %s", cfg.Compression)
	}

	return otlpmetricgrpc.New(ctx, opts...)
}

func createMetricHTTPExporter(ctx context.Context, cfg OTLPExporterConfig) (metric.Exporter, error) {
	opts := []otlpmetrichttp.Option{
		otlpmetrichttp.WithEndpoint(cfg.Endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlpmetrichttp.WithInsecure())
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlpmetrichttp.WithHeaders(cfg.Headers))
	}

	if cfg.Timeout > 0 {
		opts = append(opts, otlpmetrichttp.WithTimeout(cfg.Timeout))
	}

	switch cfg.Compression {
	case "gzip":
		opts = append(opts, otlpmetrichttp.WithCompression(otlpmetrichttp.GzipCompression))
	case "none", "":
		opts = append(opts, otlpmetrichttp.WithCompression(otlpmetrichttp.NoCompression))
	default:
		return nil, fmt.Errorf("unsupported compression: %s", cfg.Compression)
	}

	return otlpmetrichttp.New(ctx, opts...)
}

func createTraceExporter(ctx context.Context, cfg OTLPExporterConfig) (sdktrace.SpanExporter, error) {
	if !cfg.Enabled {
		return nil, nil
	}

	if cfg.Protocol == "" {
		cfg.Protocol = ProtocolGRPC
	}

	switch cfg.Protocol {
	case ProtocolGRPC:
		return createTraceGRPCExporter(ctx, cfg)
	case ProtocolHTTP:
		return createTraceHTTPExporter(ctx, cfg)
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", cfg.Protocol)
	}
}

func createTraceGRPCExporter(ctx context.Context, cfg OTLPExporterConfig) (sdktrace.SpanExporter, error) {
	opts := []otlptracegrpc.Option{
		otlptracegrpc.WithEndpoint(cfg.Endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlptracegrpc.WithInsecure())
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlptracegrpc.WithHeaders(cfg.Headers))
	}

	if cfg.Timeout > 0 {
		opts = append(opts, otlptracegrpc.WithTimeout(cfg.Timeout))
	}

	switch cfg.Compression {
	case "gzip":
		opts = append(opts, otlptracegrpc.WithCompressor("gzip"))
	case "none", "":
		// No compression
	default:
		return nil, fmt.Errorf("unsupported compression: %s", cfg.Compression)
	}

	return otlptracegrpc.New(ctx, opts...)
}

func createTraceHTTPExporter(ctx context.Context, cfg OTLPExporterConfig) (sdktrace.SpanExporter, error) {
	opts := []otlptracehttp.Option{
		otlptracehttp.WithEndpoint(cfg.Endpoint),
	}

	if cfg.Insecure {
		opts = append(opts, otlptracehttp.WithInsecure())
	}

	if len(cfg.Headers) > 0 {
		opts = append(opts, otlptracehttp.WithHeaders(cfg.Headers))
	}

	if cfg.Timeout > 0 {
		opts = append(opts, otlptracehttp.WithTimeout(cfg.Timeout))
	}

	switch cfg.Compression {
	case "gzip":
		opts = append(opts, otlptracehttp.WithCompression(otlptracehttp.GzipCompression))
	case "none", "":
		opts = append(opts, otlptracehttp.WithCompression(otlptracehttp.NoCompression))
	default:
		return nil, fmt.Errorf("unsupported compression: %s", cfg.Compression)
	}

	return otlptracehttp.New(ctx, opts...)
}
