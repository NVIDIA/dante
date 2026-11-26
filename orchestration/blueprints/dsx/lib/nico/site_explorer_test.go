// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPersistSiteExplorerMachineCreation(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is required")
	}
	for _, tc := range []struct{ name, input, enabled, want string }{
		{"enable only site section", "create_machines = false\n[site_explorer]\ncreate_machines = false\nrun_interval = \"30s\"\n[other]\ncreate_machines = false\n", "true", "create_machines = false\n[site_explorer]\ncreate_machines = true\nrun_interval = \"30s\"\n[other]\ncreate_machines = false\n"},
		{"add missing key", "[site_explorer] # discovery\noverride_target_port = 8443\n", "true", "[site_explorer] # discovery\ncreate_machines = true\noverride_target_port = 8443\n"},
		{"add missing section", "tpm_required = false\n", "true", "tpm_required = false\n\n[site_explorer]\ncreate_machines = true\n"},
		{"section without trailing newline", "[site_explorer]", "true", "[site_explorer]\ncreate_machines = true\n"},
		{"disable", "[site_explorer]\n  create_machines = true # previously enabled\n", "false", "[site_explorer]\ncreate_machines = false\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.json")
			data := map[string]string{"carbide-api-site-config.toml": tc.input, "nico-api-site-config.toml": tc.input, "unrelated": "preserve me"}
			config := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]string{"name": "nico-api-site-config-files", "namespace": "nico-system"}, "data": data}
			encoded, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(configPath, encoded, 0600); err != nil {
				t.Fatal(err)
			}
			kubectl := filepath.Join(dir, "kubectl")
			fixture := "#!/bin/sh\nset -eu\ncase \"$1\" in\nget) cat \"$NICO_TEST_CONFIG\";;\napply) cat >\"$NICO_TEST_CONFIG.next\"; mv \"$NICO_TEST_CONFIG.next\" \"$NICO_TEST_CONFIG\";;\n*) exit 2;;\nesac\n"
			if err := os.WriteFile(kubectl, []byte(fixture), 0700); err != nil {
				t.Fatal(err)
			}
			// Repeating deployment must preserve the same configuration.
			for range 2 {
				cmd := exec.Command("bash", "-c", persistSiteExplorerMachineCreationScript)
				cmd.Env = append(os.Environ(), "KUBECTL_BIN="+kubectl, "NICO_MACHINE_CREATION_ENABLED="+tc.enabled, "NICO_TEST_CONFIG="+configPath)
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("persist: %v\n%s", err, output)
				}
				updated, err := os.ReadFile(configPath)
				if err != nil {
					t.Fatal(err)
				}
				var result struct {
					Data map[string]string `json:"data"`
				}
				if err := json.Unmarshal(updated, &result); err != nil {
					t.Fatal(err)
				}
				for _, key := range []string{"carbide-api-site-config.toml", "nico-api-site-config.toml"} {
					if result.Data[key] != tc.want {
						t.Fatalf("%s: got %q, want %q", key, result.Data[key], tc.want)
					}
				}
				if result.Data["unrelated"] != "preserve me" {
					t.Fatal("unrelated data changed")
				}
			}
		})
	}
}
