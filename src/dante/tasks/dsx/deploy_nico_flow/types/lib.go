// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_flow

import shared "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"

// Config prepares Flow certificates and credentials before installing Flow.
type Config struct {
	shared.Config       `yaml:",inline"`
	PrepareDependencies *bool `yaml:"prepare_dependencies" default:"true" helptext:"Pre-apply Flow certificates and wait for Vault and PostgreSQL credentials"`
	DirectPodEndpoints  *bool `yaml:"direct_pod_endpoints" default:"false" helptext:"Resolve the Temporal frontend pod IP for single-node labs whose Kubernetes Service dataplane cannot carry application traffic"`
}

type Result = shared.Result
