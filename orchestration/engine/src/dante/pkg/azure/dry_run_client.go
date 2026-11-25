// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package azure

import (
	"context"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

type mockClient struct {
	live client
}

func (c mockClient) ResourceGroupExists(ctx context.Context, resourceGroupName string) (bool, error) {
	_ = dante_exec.RecordActionEvent("azure resources ResourceGroupExists", map[string]string{
		"resource_group": resourceGroupName,
	})
	return false, nil
}

func (c mockClient) DeleteResourceGroup(_ context.Context, resourceGroupName string) error {
	return dante_exec.RecordActionEvent("azure resources DeleteResourceGroup", map[string]string{
		"resource_group": resourceGroupName,
	})
}

func (c mockClient) EnsureResourceProviders(ctx context.Context) error {
	requiredProviders := []string{
		"Microsoft.ContainerService",
		"Microsoft.OperationalInsights",
	}
	for _, provider := range requiredProviders {
		if err := dante_exec.RecordActionEvent("azure resources RegisterProvider", map[string]string{
			"provider": provider,
		}); err != nil {
			return err
		}
	}
	return nil
}

func (c mockClient) CountAZVCPUs(ctx context.Context, req CountAZVCPUsRequest) (CountAZVCPUsResponse, error) {
	_ = dante_exec.RecordActionEvent("azure compute CountAZVCPUs", req)
	resp := CountAZVCPUsResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}

func (c mockClient) GetVMTypeCoreCount(ctx context.Context, req GetVMTypeCoreCountRequest) (GetVMTypeCoreCountResponse, error) {
	_ = dante_exec.RecordActionEvent("azure compute GetVMTypeCoreCount", req)
	resp := GetVMTypeCoreCountResponse{}
	return resp, dante_exec.RandomizeStruct(&resp)
}
