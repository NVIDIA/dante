// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Skip          *bool  `yaml:"skip" default:"false" helptext:"If true, skip serving the NICo OpenAPI specification"`
	SourcePath    string `yaml:"source_path" path:"true" helptext:"Remote unified infra-controller checkout containing the REST OpenAPI specification"`
	SpecPath      string `yaml:"spec_path" default:"rest-api/openapi/spec.yaml" helptext:"Absolute specification path or path relative to source_path"`
	ContainerName string `yaml:"container_name" default:"dante-nico-openapi" helptext:"DANTE-owned Swagger UI container name on the remote NICo host"`
	Image         string `yaml:"image" helptext:"Version-and-digest-pinned Swagger UI image; defaults to the image pinned by DANTE for browser-mock compatibility"`
	RemoteHost    string `yaml:"remote_host" default:"127.0.0.1" helptext:"Remote NICo host address where the Swagger container port is published"`
	RemotePort    int    `yaml:"remote_port" default:"8091" helptext:"Remote NICo host port published for Swagger UI"`
}

type Result struct {
	ContainerName  string `yaml:"container_name"`
	RemoteEndpoint string `yaml:"remote_endpoint"`
	URL            string `yaml:"url"`
	SpecPath       string `yaml:"spec_path"`
}
