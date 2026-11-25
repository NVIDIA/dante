// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import "github.com/nvidia/dante/src/dante/pkg/dsx/nico"

// ForgeExpectedMachineRequest describes the static BMC identity used to make
// one simulator discoverable by NICo Site Explorer.
type ForgeExpectedMachineRequest struct {
	Namespace           string
	ServiceName         string
	ServicePort         int
	ServerName          string
	BMCMACAddress       string
	BMCIPAddress        string
	BMCUsername         string
	BMCPassword         string
	ChassisSerialNumber string
}

// NICoUIDataSpec describes the API-owned logical inventory that complements a
// StratumSIM-discovered physical Machine.
type NICoUIDataSpec struct {
	SiteID              string
	MachineID           string
	ResourcePrefix      string
	IPBlockPrefix       string
	IPBlockPrefixLength int
	SubnetPrefixLength  int
	CreateInstance      bool
	// Optional dataset identities. Empty values preserve the single-H100 API.
	Machines            map[string]string
	HardwareName        string
	HardwareDescription string
}

// NICoUIDataResult contains stable IDs for the cohesive API-created dataset.
type NICoUIDataResult struct {
	TenantID            string
	TenantAccountID     string
	InstanceTypeID      string
	ComputeAllocationID string
	IPBlockID           string
	IPAllocationID      string
	TenantIPBlockID     string
	VPCID               string
	SubnetID            string
	FlatVPCID           string
	OperatingSystemID   string
	SSHKeyGroupID       string
	InstanceID          string
	InstanceIDs         map[string]string
	Created             map[string]bool
	Operations          []nico.LifecycleOperationResult
}
