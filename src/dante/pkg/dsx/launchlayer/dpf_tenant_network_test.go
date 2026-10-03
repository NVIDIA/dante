// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"os"
	"os/exec"
	"testing"

	networktypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
)

func TestModeledDPFTenantNetworkConfiguration(t *testing.T) {
	legacy, err := normalizeTenantNetwork(networktypes.TenantNetwork{})
	if err != nil || legacy.Provider != "nico-local" {
		t.Fatalf("legacy default: %+v %v", legacy, err)
	}
	base := networktypes.TenantNetwork{Provider: "modeled-dpf", WorkingDirectory: "/opt/dante/nico-vms", RouteImage: "nvcr.io/example/router:tag"}
	configured, err := normalizeTenantNetwork(base)
	if err != nil || configured.ControllerIP != "192.168.49.233" || configured.GatewayIP != "192.168.49.254" {
		t.Fatalf("modeled defaults: %+v %v", configured, err)
	}
	for name, edit := range map[string]func(*networktypes.TenantNetwork){
		"unknown provider":     func(c *networktypes.TenantNetwork) { c.Provider = "ignore" },
		"relative runtime":     func(c *networktypes.TenantNetwork) { c.WorkingDirectory = "relative" },
		"parent runtime":       func(c *networktypes.TenantNetwork) { c.WorkingDirectory = "/opt/dante/../elsewhere" },
		"NTP collision":        func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.49.203" },
		"MetalLB collision":    func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.49.220" },
		"bridge collision":     func(c *networktypes.TenantNetwork) { c.GatewayIP = "192.168.49.250" },
		"OOB instead of admin": func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.50.233" },
		"equal IPs":            func(c *networktypes.TenantNetwork) { c.GatewayIP = "192.168.49.233" },
		"missing image":        func(c *networktypes.TenantNetwork) { c.RouteImage = "" },
	} {
		t.Run(name, func(t *testing.T) {
			c := base
			edit(&c)
			if _, err := normalizeTenantNetwork(c); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}

func TestModeledDPFGatewaySafety(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 required")
	}
	command := exec.Command(python, "scripts/dpf_tenant_network_test.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("gateway tests: %v\n%s", err, output)
	}
	command = exec.Command("bash", "-n", "scripts/dpf_services_gateway.sh")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("gateway Bash syntax: %v\n%s", err, output)
	}
}
