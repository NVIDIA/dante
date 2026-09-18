// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// Every launch-layer service account that carries the Vault Agent
// annotations must be on the role's bound list, or its pod never leaves
// PodInitializing ("service account name not authorized", seen live for the
// VMaaS services).
func TestVaultAgentRoleBindsEveryLaunchLayerServiceAccount(t *testing.T) {
	for _, sa := range []string{
		"inventory", "baremetal-instance-controller", "shard-allocation", "shard-allocation-pool", "compute-provisioning", "vpc-shard",
		"tenant-mgmt", "vpc", "sg", "compute-api", "events", "events-monitor", "settings",
		"virtual-instance-controller", "vm-image-controller", "vm-images", "sg-shard",
	} {
		assert.Assert(t, strings.Contains(bootstrapVaultScript, ","+sa+",") || strings.Contains(bootstrapVaultScript, "="+sa+",") || strings.Contains(bootstrapVaultScript, ","+sa+" "), sa)
	}
}
