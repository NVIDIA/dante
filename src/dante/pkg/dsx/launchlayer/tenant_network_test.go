// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"os/exec"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

// The three tenant-network constants are spelled out in two values files
// the chart consumes directly; this pins them together so an edit to one
// side can't silently strand the other.
func TestTenantNetworkConstantsMatchValues(t *testing.T) {
	assert.Assert(t, strings.Contains(vpcShardValues, "site-prefix: __NICO_SITE_PREFIX__"), "vpc-shard.yaml site-prefix is filled per site by withNICoSite")
	assert.Assert(t, strings.Contains(baremetalInstanceControllerValues,
		`"ips":["`+LLControllerBMCAdminIP+`/24"]`), "controller Multus address")
	assert.Assert(t, strings.Contains(baremetalInstanceControllerValues,
		"ip route replace "+TenantSitePrefix+" via "+NICoLocalRouterBMCAdminIP+" dev bmcadmin src "+LLControllerBMCAdminIP+" mtu 1450"),
		"controller tenant return route")
	assert.Assert(t, strings.Contains(baremetalInstanceControllerValues, `add: ["NET_ADMIN"]`))
	// Tag, not a station-specific digest.
	assert.Assert(t, strings.Contains(baremetalInstanceControllerValues, "image: 127.0.0.1:5000/nico/nico-local-router:nico-local"))
	assert.Assert(t, !strings.Contains(baremetalInstanceControllerValues, "@sha256:"))
}

func TestConfigureNICoLocalTenantNetworkScriptContract(t *testing.T) {
	script := configureNICoLocalTenantNetworkScript()
	assert.Assert(t, !strings.Contains(script, "__LL_CONTROLLER_IP__"))
	assert.Assert(t, !strings.Contains(script, "__ROUTER_IP__"))
	assert.Assert(t, !strings.Contains(script, "__TENANT_PREFIX__"))
	assert.Assert(t, strings.Contains(script, "LL_IP="+LLControllerBMCAdminIP))
	assert.Assert(t, strings.Contains(script, "TENANT_PREFIX="+TenantSitePrefix))
	// Durable (ConfigMap) AND live (exec) router changes, both idempotent.
	assert.Assert(t, strings.Contains(script, "patch configmap nico-local-router"))
	assert.Assert(t, strings.Contains(script, `-c "network $LL_IP/32"`))
	assert.Assert(t, strings.Contains(script, `ip route replace table 10050100 "$LL_IP/32" dev bmcadmin`))
	// PXE only rolls when patched.
	assert.Assert(t, strings.Contains(script, "if [ -f /tmp/nico-pxe.json.patch ]; then"))
	assert.Assert(t, strings.Contains(script, "POSTCONDITION FAILED"))
	if _, err := exec.LookPath("bash"); err == nil {
		out, err := exec.Command("bash", "-n", "-c", script).CombinedOutput()
		assert.NilError(t, err, string(out))
	}
}
