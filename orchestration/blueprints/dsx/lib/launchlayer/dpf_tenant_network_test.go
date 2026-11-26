// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"errors"
	"os"
	"os/exec"
	"testing"

	networktypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
)

type routeSecretTarget struct {
	calls [][3]string
	fail  bool
}

func (s *routeSecretTarget) EnsureImagePullSecret(namespace, name, key string) error {
	s.calls = append(s.calls, [3]string{namespace, name, key})
	if s.fail {
		return errors.New("credential preparation failed")
	}
	return nil
}

func TestRouteCredentialUsesDSXKeyAndBothNamespaces(t *testing.T) {
	c := networktypes.TenantNetwork{Provider: "modeled-dpf", WorkingDirectory: "/opt/nico/vm", RouteImage: "nvcr.io/org/dsx/router:1"}
	target := &routeSecretTarget{}
	got, err := PrepareTenantNetworkPullSecret(target, c, "selected-dsx-fixture")
	if err != nil || got.RoutePullSecretName != "dante-dsx-registry" || len(target.calls) != 2 {
		t.Fatalf("credential selection: %+v %v %+v", got, err, target.calls)
	}
	for i, ns := range []string{"nico-system", "launchlayer-dh"} {
		if target.calls[i] != [3]string{ns, "dante-dsx-registry", "selected-dsx-fixture"} {
			t.Fatalf("wrong credential scope: %+v", target.calls)
		}
	}
	target = &routeSecretTarget{fail: true}
	if _, err := PrepareTenantNetworkPullSecret(target, c, "selected-dsx-fixture"); err == nil || len(target.calls) != 1 {
		t.Fatal("credential error did not stop preparation")
	}
}

func TestRouteCredentialPreservesExplicitSecretsAndLegacyDefaults(t *testing.T) {
	for _, test := range []struct{ provider, image, secret, key, want string }{
		{"nico-local", "", "", "key", ""},
		{"modeled-dpf", "nvcr.io/org/router:1", "caller-owned", "key", "caller-owned"},
		{"modeled-dpf", "nvcr.io/org/router:1", "", "", ""},
		{"modeled-dpf", "registry.example/router:1", "", "key", ""},
	} {
		target := &routeSecretTarget{}
		c := networktypes.TenantNetwork{Provider: test.provider, WorkingDirectory: "/opt/nico/vm", RouteImage: test.image, RoutePullSecretName: test.secret}
		got, err := PrepareTenantNetworkPullSecret(target, c, test.key)
		if err != nil || got.RoutePullSecretName != test.want || len(target.calls) != 0 {
			t.Fatalf("unexpected credential write: %+v %v %+v", got, err, target.calls)
		}
	}
}

func TestModeledDPFTenantNetworkConfiguration(t *testing.T) {
	legacy, err := normalizeTenantNetwork(networktypes.TenantNetwork{})
	if err != nil || legacy.Provider != "nico-local" {
		t.Fatalf("legacy default: %+v %v", legacy, err)
	}
	base := networktypes.TenantNetwork{Provider: "modeled-dpf", WorkingDirectory: "/opt/dante/nico-vms", RouteImage: "nvcr.io/example/router:tag"}
	configured, err := normalizeTenantNetwork(base)
	if err != nil || configured.ControllerIP != "192.168.49.233" || configured.GatewayIP != "192.168.49.254" || configured.SitePrefix != "7.243.100.0/25" {
		t.Fatalf("modeled defaults: %+v %v", configured, err)
	}
	for name, edit := range map[string]func(*networktypes.TenantNetwork){
		"host address prefix":  func(c *networktypes.TenantNetwork) { c.SitePrefix = "10.123.0.1/24" },
		"IPv6 prefix":          func(c *networktypes.TenantNetwork) { c.SitePrefix = "fd00::/64" },
		"all routes prefix":    func(c *networktypes.TenantNetwork) { c.SitePrefix = "0.0.0.0/0" },
		"invalid prefix":       func(c *networktypes.TenantNetwork) { c.SitePrefix = "10.123.0.0/99" },
		"uncanonical prefix":   func(c *networktypes.TenantNetwork) { c.SitePrefix = "10.123.0.0/024" },
		"unknown provider":     func(c *networktypes.TenantNetwork) { c.Provider = "ignore" },
		"relative runtime":     func(c *networktypes.TenantNetwork) { c.WorkingDirectory = "relative" },
		"parent runtime":       func(c *networktypes.TenantNetwork) { c.WorkingDirectory = "/opt/dante/../elsewhere" },
		"NTP collision":        func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.49.203" },
		"MetalLB collision":    func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.49.220" },
		"bridge collision":     func(c *networktypes.TenantNetwork) { c.GatewayIP = "192.168.49.250" },
		"OOB instead of admin": func(c *networktypes.TenantNetwork) { c.ControllerIP = "192.168.50.233" },
		"equal IPs":            func(c *networktypes.TenantNetwork) { c.GatewayIP = "192.168.49.233" },
		"missing image":        func(c *networktypes.TenantNetwork) { c.RouteImage = "" },
		"invalid pull secret":  func(c *networktypes.TenantNetwork) { c.RoutePullSecretName = "unsafe/name" },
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

func TestModeledDPFExplicitSitePrefix(t *testing.T) {
	c := networktypes.TenantNetwork{Provider: "modeled-dpf", WorkingDirectory: "/opt/nico/vm", RouteImage: "nvcr.io/org/router:1", SitePrefix: "10.123.0.0/24"}
	got, err := normalizeTenantNetwork(c)
	if err != nil || got.SitePrefix != c.SitePrefix {
		t.Fatalf("selected prefix lost: %+v %v", got, err)
	}
}
