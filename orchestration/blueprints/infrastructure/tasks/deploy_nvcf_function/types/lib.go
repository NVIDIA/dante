// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_function

type Result struct {
	TLSEnabled bool
}

type DeploymentSpecification struct {
	InstanceType          string   `yaml:"instance_type" json:"instanceType" helptext:"The instance type to use for deployment"`
	GPU                   string   `yaml:"gpu" json:"gpu" helptext:"The GPU type to use for deployment"`
	MinInstances          string   `yaml:"min_instances" json:"minInstances" default:"0" helptext:"Minimum number of instances to deploy"`
	MaxInstances          string   `yaml:"max_instances" json:"maxInstances" default:"1" helptext:"Maximum number of instances to deploy"`
	MaxRequestConcurrency int      `yaml:"max_request_concurrency" json:"maxRequestConcurrency" default:"1" helptext:"Maximum number of concurrent requests per instance"`
	Regions               []string `yaml:"regions" json:"regions" helptext:"Regions to deploy to"`
	Clusters              []string `yaml:"clusters" json:"clusters" helptext:"Clusters to deploy to"`
	Attributes            []string `yaml:"attributes" json:"attributes" helptext:"Attributes required for deployment"`
}

type Config struct {
	FunctionID                   string                  `yaml:"function_id" helptext:"The ID of the NVCF function to deploy. If not provided, will be taken from setup-infra results."`
	VersionID                    string                  `yaml:"version_id" helptext:"The version of the function to deploy. If not provided, will be taken from setup-infra results."`
	SkipDeploymentSpecValidation bool                    `yaml:"skip_deployment_spec_validation" default:"false" helptext:"If true, skips the deployment spec validation. Currently required for self-hosted NVCF control planes, which don't have cluster APIs"`
	DeploymentSpecification      DeploymentSpecification `yaml:"deployment_specification" helptext:"Specifications for deploying the function"`
	Skip                         bool                    `yaml:"skip" default:"false" helptext:"If true, skips this task entirely"`
}
