// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import "testing"

func TestNicoPreparationBoundaryIsInvocationScoped(t *testing.T) {
	conf, err := LoadWorkflowConfigFromLiteral(`tasks:
  deploy-nico: {}
workflows:
  preparation:
    - name: deploy-nico
      config: {stop_after: install-nico-vm-prereqs}
`)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := conf.WithTaskInvocationConfig(conf.Workflows["preparation"][0])
	if err != nil {
		t.Fatal(err)
	}
	if invocation.Tasks.DeployNico.StopAfter != "install-nico-vm-prereqs" || conf.Tasks.DeployNico.StopAfter != "" {
		t.Fatal("invocation boundary modified the base task")
	}
}
