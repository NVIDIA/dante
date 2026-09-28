// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func decodeSRIOV(t *testing.T, req TenantSDNRequest) (map[string]any, map[string]any) {
	t.Helper()
	manifest, err := sriovDevicePluginManifest(req)
	if err != nil {
		t.Fatal(err)
	}
	decoder := yaml.NewDecoder(strings.NewReader(manifest))
	var config, ds map[string]any
	if err := decoder.Decode(&config); err != nil {
		t.Fatal(err)
	}
	if err := decoder.Decode(&ds); err != nil {
		t.Fatal(err)
	}
	return config, ds
}

func TestSRIOVManifestRegistersOnlyConfiguredVFs(t *testing.T) {
	cm, ds := decodeSRIOV(t, TenantSDNRequest{})
	var cfg struct {
		Resources []struct {
			Name      string `json:"resourceName"`
			Prefix    string `json:"resourcePrefix"`
			Selectors []struct {
				Devices []string `json:"devices"`
				Drivers []string `json:"drivers"`
			} `json:"selectors"`
		} `json:"resourceList"`
	}
	if err := json.Unmarshal([]byte(cm["data"].(map[string]any)["config.json"].(string)), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Resources) != 1 || cfg.Resources[0].Prefix+"/"+cfg.Resources[0].Name != "nvidia.com/asap2_vf" {
		t.Fatalf("wrong resource: %+v", cfg)
	}
	s := cfg.Resources[0].Selectors[0]
	if len(s.Devices) != 1 || s.Devices[0] != "101e" || len(s.Drivers) != 1 || s.Drivers[0] != "mlx5_core" {
		t.Fatalf("selector can claim unintended devices: %+v", s)
	}
	pod := ds["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	if pod["nodeSelector"].(map[string]any)["nodeType"] != "gpu" || pod["hostNetwork"] != true {
		t.Fatalf("wrong worker placement: %+v", pod)
	}
}

func TestSRIOVOverridesRoundTripAndRollPodsOnConfigChange(t *testing.T) {
	req := TenantSDNRequest{SRIOVResourceConfig: `{"resourceList":[{"resourceName":"test","selectors":[{"pfNames":["ens18np0#0-1"]}]}]}`, SRIOVDevicePluginImage: "registry.example/plugin:test", SRIOVNodeSelector: map[string]string{"custom": "true"}}
	cm, ds := decodeSRIOV(t, req)
	if cm["data"].(map[string]any)["config.json"] != req.SRIOVResourceConfig {
		t.Fatal("resource JSON was modified")
	}
	template := ds["spec"].(map[string]any)["template"].(map[string]any)
	pod := template["spec"].(map[string]any)
	if pod["nodeSelector"].(map[string]any)["custom"] != "true" {
		t.Fatal("selector override lost")
	}
	if pod["containers"].([]any)[0].(map[string]any)["image"] != req.SRIOVDevicePluginImage {
		t.Fatal("image override lost")
	}
	_, original := decodeSRIOV(t, TenantSDNRequest{})
	old := original["spec"].(map[string]any)["template"].(map[string]any)["metadata"].(map[string]any)["annotations"]
	now := template["metadata"].(map[string]any)["annotations"]
	if old.(map[string]any)["dante.nvidia.com/config-sha256"] == now.(map[string]any)["dante.nvidia.com/config-sha256"] {
		t.Fatal("changed config will not restart plugin")
	}
}

func TestSRIOVRejectsInvalidResourceConfig(t *testing.T) {
	for _, config := range []string{`not json`, `{}`, `{"resourceList":[]}`, `{"resourceList":"wrong"}`} {
		if _, err := sriovDevicePluginManifest(TenantSDNRequest{SRIOVResourceConfig: config}); err == nil {
			t.Fatalf("accepted %q", config)
		}
	}
}

func TestSRIOVDryRunDoesNotStageManifest(t *testing.T) {
	old := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = old })
	t.Setenv("HOME", t.TempDir())
	if err := InstallTenantSRIOVDevicePlugin(nico.NewClient(""), TenantSDNRequest{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("HOME"), ".dante")); !os.IsNotExist(err) {
		t.Fatalf("dry-run staged files: %v", err)
	}
}
