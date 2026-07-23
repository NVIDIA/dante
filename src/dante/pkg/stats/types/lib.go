// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// OTLPCollectorConfig contains OTLP exporter configurations for metrics and traces
type OTLPCollectorConfig struct {
	Metrics OTLPExporterConfig `yaml:"metrics" helptext:"OTLP metrics exporter configuration"`
	Traces  OTLPExporterConfig `yaml:"traces" helptext:"OTLP traces exporter configuration"`
}

// OTLPExporterConfig configures an OTLP exporter (metrics or traces)
type OTLPExporterConfig struct {
	Enabled     bool              `yaml:"enabled" default:"false" helptext:"Enable OTLP exporter"`
	Endpoint    string            `yaml:"endpoint" default:"localhost:4317" helptext:"OTLP collector endpoint (host:port)"`
	Protocol    string            `yaml:"protocol" default:"grpc" helptext:"Protocol to use (grpc or http)"`
	Headers     map[string]string `yaml:"headers" helptext:"Additional headers to send with requests (e.g., for authentication)"`
	Timeout     string            `yaml:"timeout" default:"10s" helptext:"Timeout for exporter requests"`
	Insecure    bool              `yaml:"insecure" default:"true" helptext:"Disable TLS verification"`
	Compression string            `yaml:"compression" default:"gzip" helptext:"Compression algorithm (gzip or none)"`
}
