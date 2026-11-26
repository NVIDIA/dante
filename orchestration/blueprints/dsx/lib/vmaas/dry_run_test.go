// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestTenantBootstrapDryRunRecordsWithoutLiveIdentities(t *testing.T) {
	for _, test := range []struct {
		name    string
		actions int
		run     func(*testing.T, nico.Client)
	}{
		{name: "control plane", actions: 1, run: func(t *testing.T, client nico.Client) {
			result, err := CreateTenantControlPlane(client, TenantControlPlaneRequest{Name: "planned-tenant"})
			assert.NilError(t, err)
			assert.Equal(t, result.Endpoint, "")
			assert.Equal(t, result.KubeconfigSecret, KubeconfigSecretName("planned-tenant"))
		}},
		{name: "SDN releases", actions: 7, run: func(t *testing.T, client nico.Client) {
			result, err := InstallTenantSDN(client, TenantSDNRequest{})
			assert.NilError(t, err)
			assert.Equal(t, result.APIServer, "")
		}},
		{name: "workers", actions: 6, run: func(t *testing.T, client nico.Client) {
			result, err := ProvisionTenantWorker(client, WorkerRequest{})
			assert.NilError(t, err)
			assert.DeepEqual(t, result, []WorkerResult{{InstanceType: DefaultWorkerInstanceType}, {InstanceType: DefaultGPUWorkerInstanceType}})
		}},
		{name: "golden image", actions: 1, run: func(t *testing.T, client nico.Client) {
			result, err := CreateVMImage(client, VMImageRequest{Name: "planned-image"})
			assert.NilError(t, err)
			assert.DeepEqual(t, result, VMImageResult{Name: "planned-image", Source: DefaultVMImageSource, Capacity: DefaultVMImageCapacity})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocations, actions := hostQEMUTestExecution(t, "dry-run")
			test.run(t, nico.NewClient(""))
			_, err := os.Stat(invocations)
			assert.Assert(t, os.IsNotExist(err), "dry-run executed a host command")
			recorded, err := os.ReadFile(actions)
			assert.NilError(t, err)
			assert.Equal(t, strings.Count(string(recorded), "\n"), test.actions)
		})
	}
}

func TestTenantBootstrapStandardStillRequiresReadinessMarkers(t *testing.T) {
	for _, test := range []struct {
		name, wantError string
		run             func(nico.Client) error
	}{
		{name: "control plane", wantError: "readiness markers missing", run: func(client nico.Client) error {
			_, err := CreateTenantControlPlane(client, TenantControlPlaneRequest{})
			return err
		}},
		{name: "SDN", wantError: "tenant API server not reported", run: func(client nico.Client) error {
			_, err := InstallTenantSDN(client, TenantSDNRequest{})
			return err
		}},
		{name: "worker", wantError: "no RUNNING", run: func(client nico.Client) error {
			_, err := ProvisionTenantWorker(client, WorkerRequest{InstanceType: DefaultWorkerInstanceType})
			return err
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			invocations, _ := hostQEMUTestExecution(t, "standard")
			assert.ErrorContains(t, test.run(nico.NewClient("")), test.wantError)
			_, err := os.Stat(invocations)
			assert.NilError(t, err, "standard mode did not execute the mock client")
		})
	}
}
