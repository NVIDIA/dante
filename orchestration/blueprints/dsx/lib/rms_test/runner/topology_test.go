// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package runner

import (
	"os"
	"path/filepath"
	"testing"

	topologygen "github.com/nvidia/dante/src/dante/pkg/dsx/rms_test/topology"
	"gotest.tools/v3/assert"
)

func TestLoadRackNodesReadsGeneratedVRNVL72Topology(t *testing.T) {
	contents, err := topologygen.GenerateVRNVL72(42)
	assert.NilError(t, err)
	path := filepath.Join(t.TempDir(), "vr_nvl72_42_racks.yaml")
	assert.NilError(t, os.WriteFile(path, contents, 0o644))

	nodes, err := loadRackNodes(
		path,
		"lab-vera-rubin-rack-42",
		"00000000-0000-4000-8000-000000000042",
	)
	assert.NilError(t, err)
	assert.Equal(t, len(nodes.computes), 18)
	assert.Equal(t, len(nodes.switches), 9)
	assert.Equal(t, len(nodes.all), 27)
	assert.Equal(t, nodes.computes[0].BmcEndpoint.Interface.IpAddress, "198.19.10.78")
	assert.Equal(t, nodes.computes[0].BmcEndpoint.Credentials.GetUserPass().Username, "root")
	assert.Equal(t, nodes.computes[0].BmcEndpoint.Credentials.GetUserPass().Password, "0penBmc")
	assert.Equal(t, nodes.switches[8].HostEndpoint.Interface.IpAddress, "198.19.10.113")

	primary, err := nodes.selectNodes("primary_switch")
	assert.NilError(t, err)
	assert.Equal(t, len(primary), 1)
	assert.Equal(t, primary[0].NodeId, "switch-01")

	computeAndSwitch, err := nodes.selectNodes("computes,switches")
	assert.NilError(t, err)
	assert.Equal(t, len(computeAndSwitch), 27)

	deduplicated, err := nodes.selectNodes("primary_switch,switch-01")
	assert.NilError(t, err)
	assert.Equal(t, len(deduplicated), 1)
}
