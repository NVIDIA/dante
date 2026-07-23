// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_infra

type Config struct {
	NVCF NVCFConfig `yaml:"nvcf"`
	BYOC BYOCConfig `yaml:"byoc"`
	Skip bool       `yaml:"skip" default:"false"`
}

type BYOCConfig struct {
	ClusterID         string `yaml:"cluster_id" helptext:"The ID of the cluster to use."`
	ClusterServiceKey string `yaml:"cluster_service_key" helptext:"The service key of the cluster to create."`
	Region            string `yaml:"region" default:"us-west-1"`
}

// NVCFConfig contains configuration for NVCF streaming function
type NVCFConfig struct {
	StreamingFunctionName   string `yaml:"streaming_function_name"`
	StreamingServerPort     int    `yaml:"streaming_server_port" default:"49100"`
	ControlServerPort       int    `yaml:"control_server_port" default:"8011"`
	StreamingContainerImage string `yaml:"streaming_container_image"`
	ContainerEnvironment    []struct {
		Key   string `yaml:"key"`
		Value string `yaml:"value"`
	} `yaml:"container_environment"`
	ContainerSecret []struct {
		Name  string `yaml:"name"`
		Value string `yaml:"value"`
	} `yaml:"container_secret"`

	FunctionID string `yaml:"function_id" helptext:"If set, uses this function ID as the output of this task, instead of creating a new one."`
	VersionID  string `yaml:"version_id" helptext:"If set, uses this function version ID as the output of this task, instead of creating a new one."`
}

// Result contains any outputs from the deploy_infra state
// that might be needed by subsequent states
type Result struct {
	NVCFFunctionID string
	NVCFVersionID  string

	ProxyAddress string
	ProxyPort    int
}
