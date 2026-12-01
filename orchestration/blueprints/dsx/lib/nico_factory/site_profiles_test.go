// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	factorytypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico_factory/types"
	"strings"
	"testing"
)

func TestSiteSwitchCertificateServicesMatchHardwareProfile(t *testing.T) {
	for _, family := range []string{"gb200", "vrnvl72", ""} {
		t.Run(family, func(t *testing.T) {
			config := coreTOML(factorytypes.SiteRequest{RackProductFamily: family})
			_, services, configured := strings.Cut(config, "[switch_state_controller]\n")
			if family != "gb200" {
				if configured {
					t.Fatal("non-GB200 site lost its native service defaults")
				}
				return
			}
			if !configured {
				t.Fatal("GB200 site must explicitly select NVOS 25.02.2553 certificate services")
			}
			if strings.Contains(services, "scale_up_fabric_telemetry_interface") {
				t.Fatal("GB200 selected the unavailable gNMI mTLS schema")
			}
			for _, service := range []string{"nvue_api", "scale_up_fabric_telemetry", "scale_up_fabric_manager"} {
				if !strings.Contains(services, `"`+service+`"`) {
					t.Fatalf("GB200 omitted supported service %s", service)
				}
			}
		})
	}
}

func TestCapturedBlueFieldPolicyRequiresExplicitWorkshopProfile(t *testing.T) {
	for _, profile := range []struct{ id, family string }{
		{"WORKSHOP_3_1_1", "gb200"},
		{"WORKSHOP_3_1_1", "vrnvl72"},
		{"ANOTHER_GB200_RACK", "gb200"},
		{"", ""},
	} {
		config := coreTOML(factorytypes.SiteRequest{RackProfileID: profile.id, RackProductFamily: profile.family})
		configured := strings.Contains(config, "[dpu_config.dpu_models.bluefield3]")
		for _, name := range []string{"EXTERNAL", "INTERNAL", "PRIVILEGED_INTERNAL"} {
			if strings.Contains(config, "[fnn.routing_profiles."+name+"]") != configured {
				t.Fatalf("workshop FNN routing profile %s is missing or escaped its fixture: %+v", name, profile)
			}
		}
		if strings.Contains(config, "[pools.external-vpc-vni]") != configured {
			t.Fatalf("workshop external VPC VNI pool is missing or escaped its fixture: %+v", profile)
		}
		nicPolicy := strings.Contains(config, `dpu_nic_firmware_update_versions = ["32.43.1008"]`)
		if nicPolicy != configured {
			t.Fatalf("DPU NIC update policy must match the captured workshop firmware: %+v", profile)
		}
		if configured != (profile.id == "WORKSHOP_3_1_1" && profile.family == "gb200") {
			t.Fatalf("captured firmware policy escaped its explicit fixture: %+v", profile)
		}
	}
}

func TestGoScoutSiteUsesSupportedUnprivilegedPluginPolicy(t *testing.T) {
	image := "registry.example/scout@sha256:" + strings.Repeat("a", 64)
	config := coreTOML(factorytypes.SiteRequest{RackProductFamily: "gb200", RackProfileID: "SIM_SCALE_25_1_1", SimulationProbeImage: image})
	for _, want := range []string{`approved_plugin_registries = ["registry.example"]`, `allow_privileged_plugins = false`, `allow_full_host_plugins = false`, `[dpu_config.dpu_models.bluefield3]`} {
		if !strings.Contains(config, want) {
			t.Fatal("missing explicit synthetic-site policy", want)
		}
	}
	if strings.Count(config, "[machine_validation_config]") != 1 {
		t.Fatal("invalid duplicate plugin configuration")
	}
	ordinary := coreTOML(factorytypes.SiteRequest{RackProductFamily: "gb200", RackProfileID: "SIM_SCALE_25_1_1"})
	if strings.Contains(ordinary, "approved_plugin_registries") {
		t.Fatal("simulation policy escaped its explicit image input")
	}
}

func TestGoScoutGB200PowerShelfUsesSupportedRMSVendor(t *testing.T) {
	for _, tc := range []struct{ family, image, vendor string }{
		{"gb200", "registry.example/scout@sha256:" + strings.Repeat("a", 64), "liteon"},
		{"gb200", "", "nvidia"}, {"vrnvl72", "registry.example/scout@sha256:" + strings.Repeat("a", 64), "nvidia"},
	} {
		config := coreTOML(factorytypes.SiteRequest{RackProductFamily: tc.family, RackProfileID: "workshop", SimulationProbeImage: tc.image})
		if !strings.Contains(config, "[rack_profiles.\"workshop\".rack_capabilities.power_shelf]\nvendor = "+"\""+tc.vendor+"\"") {
			t.Fatalf("wrong shelf vendor for %+v", tc)
		}
		for _, role := range []string{"compute", "switch"} {
			if !strings.Contains(config, "[rack_profiles.\"workshop\".rack_capabilities."+role+"]\nvendor = \"nvidia\"") {
				t.Fatalf("changed %s vendor", role)
			}
		}
	}
}
