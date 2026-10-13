// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package create_launch_layer_tenant

type Config struct {
	Skip         *bool  `yaml:"skip" default:"false" helptext:"If true, skip create-launch-layer-tenant"`
	OrgID        string `yaml:"org_id" default:"ncx" helptext:"tenant-mgmt org id of the tenant that owns instance requests (the VMaaS request tasks' org_id)"`
	OrgName      string `yaml:"org_name" helptext:"Display name of the tenant (default: org_id)"`
	CSCNamespace string `yaml:"csc_namespace" default:"launchlayer-csc" helptext:"Namespace of the tenant-mgmt Service"`
}

type Result struct {
	Done  bool   `yaml:"done"`
	OrgID string `yaml:"org_id"`
}
