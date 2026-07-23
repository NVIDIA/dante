// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_nvcf_function

// Config contains configuration for deploying NVCF streaming functions
type Config struct {
	StreamingFunctionName   string `yaml:"streaming_function_name" helptext:"Name of the NVCF streaming function to create"`
	StreamingServerPort     int    `yaml:"streaming_server_port" default:"49100" helptext:"Port for the streaming server"`
	ControlServerPort       int    `yaml:"control_server_port" default:"8011" helptext:"Port for the control server"`
	StreamingContainerImage string `yaml:"streaming_container_image" helptext:"Container image for the streaming function"`
	ContainerEnvironment    []struct {
		Key   string `yaml:"key"`
		Value string `yaml:"value"`
	} `yaml:"container_environment" helptext:"List of environment variables for the container"`
	ContainerSecret []struct {
		Name  string `yaml:"name"`
		Value string `yaml:"value"`
	} `yaml:"container_secret" helptext:"List of environment variables which are for sensitive information like API keys, credentials, or tokens, use Secrets instead of environment variables"`
	LogsTelemetryID    string `yaml:"logs_telemetry_id" helptext:"Telemetry ID for log opentelmetry endpoint"`
	MetricsTelemetryID string `yaml:"metrics_telemetry_id" helptext:"Telemetry ID for metrics opentelmetry endpoint"`

	FunctionID string `yaml:"function_id" helptext:"If set, uses this function ID as the output of this task, instead of creating a new one."`
	VersionID  string `yaml:"version_id" helptext:"If set, uses this function version ID as the output of this task, instead of creating a new one."`
	Skip       bool   `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// Result contains any outputs from the create_nvcf_function task
// that might be needed by subsequent tasks
type Result struct {
	NVCFFunctionID string
	NVCFVersionID  string

	ProxyAddress string
	ProxyPort    int

	// To avoid circular dependencies, we return the proxy as an any
	// It will return nil if the proxy is not created/launched
	Proxy any `json:"-"`
}
