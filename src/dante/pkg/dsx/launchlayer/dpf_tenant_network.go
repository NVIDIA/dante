// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/netip"
	"path"
	"strings"

	networktypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

//go:embed scripts/dpf_tenant_network.py
var dpfTenantNetworkScript string

//go:embed scripts/dpf_services_gateway.sh
var dpfServicesGatewayScript string

// DeployLaunchLayerDHWithTenantNetwork selects a real lab gateway for both DH upgrades.
// The legacy provider remains the default; modeled-dpf requires the owned VM runtime.
func DeployLaunchLayerDHWithTenantNetwork(client nico.Client, network networktypes.TenantNetwork, vmaas bool, selection nico_types.HelmReleaseOverride) error {
	var values []string
	if vmaas {
		values = []string{vmaasServicesValues}
	}
	return deployLaunchLayerDH(client, network, values, selection)
}

func normalizeTenantNetwork(c networktypes.TenantNetwork) (networktypes.TenantNetwork, error) {
	if c.Provider == "" {
		c.Provider = "nico-local"
	}
	if c.Provider == "nico-local" {
		return c, nil
	}
	if c.Provider != "modeled-dpf" {
		return c, fmt.Errorf("unsupported tenant network provider %q", c.Provider)
	}
	if !path.IsAbs(c.WorkingDirectory) || path.Clean(c.WorkingDirectory) != c.WorkingDirectory || c.WorkingDirectory == "/" {
		return c, fmt.Errorf("modeled-dpf tenant network requires an absolute, clean NICo VM working_directory")
	}
	if c.ControllerIP == "" {
		c.ControllerIP = "192.168.49.233"
	}
	if c.GatewayIP == "" {
		c.GatewayIP = "192.168.49.254"
	}
	for _, value := range []string{c.ControllerIP, c.GatewayIP} {
		ip, err := netip.ParseAddr(value)
		// This provider implements the modeled-DPF reference topology. Reserve only
		// the unused tail, excluding the host bridge (.250) and broadcast (.255).
		if err != nil || !ip.Is4() || !netip.MustParsePrefix("192.168.49.0/24").Contains(ip) || ip.As4()[3] < 233 || ip.As4()[3] == 250 || ip.As4()[3] == 255 {
			return c, fmt.Errorf("modeled-dpf address %q is outside the reserved admin range (233-254, excluding 250)", value)
		}
	}
	if c.ControllerIP == c.GatewayIP {
		return c, fmt.Errorf("controller and gateway addresses must differ")
	}
	if strings.TrimSpace(c.RouteImage) == "" || strings.ContainsAny(c.RouteImage, "\n\r\x00") {
		return c, fmt.Errorf("modeled-dpf requires a route_image containing iproute2")
	}
	return c, nil
}

func prepareTenantNetwork(client nico.Client, selection nico_types.HelmReleaseOverride, c networktypes.TenantNetwork) (nico_types.HelmReleaseOverride, networktypes.TenantNetwork, error) {
	c, err := normalizeTenantNetwork(c)
	if err != nil || c.Provider != "modeled-dpf" {
		return selection, c, err
	}
	if err := runDPFTenantNetwork(client, c, "prepare"); err != nil {
		return selection, c, err
	}
	selection.ValuesFiles = append(append([]string(nil), selection.ValuesFiles...), path.Join(c.WorkingDirectory, "dpf/runtime/services-gateway/values.json"))
	return selection, c, nil
}

func runDPFTenantNetwork(client nico.Client, c networktypes.TenantNetwork, mode string) error {
	payload, err := json.Marshal(map[string]string{"working_directory": c.WorkingDirectory, "controller_ip": c.ControllerIP, "gateway_ip": c.GatewayIP, "route_image": c.RouteImage, "mode": mode, "gateway_script": dpfServicesGatewayScript})
	if err != nil {
		return err
	}
	// Client execution supplies explicit dry-run behavior and target kubeconfig.
	return client.RunScript("set -euo pipefail\npython3 - <<'DANTE_DPF_NETWORK_PY'\n"+dpfTenantNetworkScript+"\nDANTE_DPF_NETWORK_PY\n", map[string]string{"DANTE_DPF_TENANT_NETWORK": string(payload)})
}
