// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_gpu_operator

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/utils"
)

func TestMIGConfigUnmarshalYAML(t *testing.T) {
	const lit = `
enabled: true
driver_version: "580.1"
cluster_mig_strategy: auto
mixed-mig:
  type: mixed
  profiles:
    - v1.16G
single-mig:
  type: single
  profiles:
    - 2g.48gb+gfx
`
	var m MIGConfig
	if err := utils.LoadYamlBytes(&m, []byte(lit)); err != nil {
		t.Fatal(err)
	}
	if !m.EnabledValue() || m.DriverVersion != "580.1" || m.ClusterMigStrategy != "auto" {
		t.Fatalf("enabled/driver/strategy: %+v", m)
	}
	if len(m.NodeGroups) != 2 {
		t.Fatalf("node groups: %+v", m.NodeGroups)
	}
}

func TestMIGConfigOmittedEnabled(t *testing.T) {
	const lit = `
driver_version: "1"
a-pool:
  type: single
  profiles: ["1g.10gb"]
`
	var m MIGConfig
	if err := utils.LoadYamlBytes(&m, []byte(lit)); err != nil {
		t.Fatal(err)
	}
	if m.Enabled != nil {
		t.Fatalf("expected nil enabled, got %v", m.Enabled)
	}
	if m.EnabledValue() {
		t.Fatal("expected EnabledValue false when enabled omitted")
	}
}
