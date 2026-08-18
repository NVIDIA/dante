// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/exec"
	"gotest.tools/v3/assert"
)

func TestAddMachineATronInstancesDryRun(t *testing.T) {
	originalMode := exec.DefaultExecMode
	exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { exec.DefaultExecMode = originalMode })

	result, err := NewRemoteClient(nil, "/home/nico/.kube/config").AddMachineATronInstances(MachineATronRequest{
		SourcePath: "/home/nico/infra-controller", Instances: 10,
		ImageRegistry: "registry.example/nico", ImageTag: "abc123",
	})
	assert.NilError(t, err)
	assert.Equal(t, result.Instances, 10)
	assert.Equal(t, result.Release, "nico-machine-a-tron")
	assert.Equal(t, result.Namespace, "nico-mat")
}

func TestAddMachineATronInstancesValidatesRequest(t *testing.T) {
	client := NewRemoteClient(nil, "/home/nico/.kube/config")
	_, err := client.AddMachineATronInstances(MachineATronRequest{Instances: 10, ImageRegistry: "registry.example/nico", ImageTag: "abc123"})
	assert.ErrorContains(t, err, "source path")
	_, err = client.AddMachineATronInstances(MachineATronRequest{SourcePath: "/src", Instances: 0, ImageRegistry: "registry.example/nico", ImageTag: "abc123"})
	assert.ErrorContains(t, err, "greater than zero")
	_, err = client.AddMachineATronInstances(MachineATronRequest{SourcePath: "/src", Instances: 10, ImageTag: "abc123"})
	assert.ErrorContains(t, err, "image registry")
	_, err = client.AddMachineATronInstances(MachineATronRequest{SourcePath: "/src", Instances: 10, ImageRegistry: "registry.example/nico"})
	assert.ErrorContains(t, err, "image tag")
}
