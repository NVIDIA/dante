// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

// TenantNetwork selects the lab gateway that connects LaunchLayer to tenant VRFs.
type TenantNetwork struct {
	SitePrefix          string `yaml:"site_prefix" default:"7.243.100.0/25" helptext:"Canonical IPv4 NICo site-fabric CIDR used by the modeled-DPF return routes and gateway NAT; must match the selected site IP block"`
	Provider            string `yaml:"provider" default:"nico-local" helptext:"Tenant gateway provider: nico-local or modeled-dpf"`
	WorkingDirectory    string `yaml:"working_directory" helptext:"NICo VM working directory on the target; required for modeled-dpf"`
	ControllerIP        string `yaml:"controller_ip" default:"192.168.49.233" helptext:"Reserved modeled-DPF controller address on the admin subnet; checked for occupancy"`
	GatewayIP           string `yaml:"gateway_ip" default:"192.168.49.254" helptext:"Reserved modeled-DPF ToR services gateway address on the admin subnet; checked for occupancy"`
	RouteImage          string `yaml:"route_image" helptext:"Image containing iproute2 for return-route init containers; defaults to image_registry's nico-vm-router reference"`
	RoutePullSecretName string `yaml:"route_pull_secret_name" helptext:"Route-image pull secret in nico-system and launchlayer-dh; empty auto-selects the dedicated DSX secret for NVCR when image_registry supplies an API key, otherwise retains existing credentials"`
}
