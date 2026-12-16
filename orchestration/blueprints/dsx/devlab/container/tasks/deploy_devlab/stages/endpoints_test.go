// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stages

import (
	"github.com/nvidia/dante/src/dante/tasks"
	"testing"
)

func TestWorkshopUIForwardingIsOptInAndUsesConfiguredPorts(t *testing.T) {
	var c tasks.WorkflowConfig
	if got := FleetUIEndpoints(c); len(got) != 0 {
		t.Fatal("disabled UI acquired endpoints")
	}
	yes, no := true, false
	c.Global.Visualizer.Enabled = &yes
	c.Global.Visualizer.NICoUI.Enabled = &yes
	c.Global.Visualizer.NICoRESTProxy = tasks.VisualizerHTTPProxyConfig{Enabled: &yes, LocalHost: "127.0.0.1", LocalPort: 28401, RemotePort: 18388}
	c.Global.Visualizer.KeycloakProxy = tasks.VisualizerHTTPProxyConfig{Enabled: &no}
	got := FleetUIEndpoints(c)
	if len(got) != 1 || got[0].LocalPort != 28401 || got[0].RemotePort != 18388 {
		t.Fatalf("workspace forwarding contract changed: %+v", got)
	}
	c.Global.Visualizer.NICoUI.Enabled = &no
	closed := false
	retained, err := (Fleet{workflow: c}).retainUIForwards(nil, func() { closed = true }, "unused")
	if err != nil || retained || closed {
		t.Fatal("disabled UI touched SSH ownership", err)
	}
}
