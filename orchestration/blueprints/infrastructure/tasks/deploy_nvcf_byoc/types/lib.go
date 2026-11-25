// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_byoc

// Config contains configuration for deploying NVCF BYOC (Bring Your Own Cluster)
type Config struct {
	ClusterID         string `yaml:"cluster_id" helptext:"The ID of the cluster to use."`
	ClusterServiceKey string `yaml:"cluster_service_key" helptext:"The service key of the cluster to create."`
	Region            string `yaml:"region" default:"us-west-1" helptext:"AWS region for the cluster"`
	Skip              bool   `yaml:"skip" default:"false" helptext:"Skip this task entirely"`
}

// Result contains any outputs from the deploy_nvcf_byoc task
// that might be needed by subsequent tasks
type Result struct {
}
