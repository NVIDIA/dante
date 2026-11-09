// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBMCImageUpgradePreservesEffectiveBootSettings(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("BMC deployment helper requires jq")
	}
	script, err := managedHostAssets.ReadFile("assets/nico-local/upgrade-bmc-image.sh")
	if err != nil {
		t.Fatal(err)
	}
	boot := func(override map[string]any, reverse bool) string {
		order := []string{"Boot0000", "Boot0001"}
		if reverse {
			order[0], order[1] = order[1], order[0]
		}
		value := map[string]any{"BootOptions": map[string]any{"@odata.id": "/redfish/v1/Systems/System.Embedded.1/BootOptions"}, "BootOrder": order}
		for key, entry := range override {
			value[key] = entry
		}
		data, err := json.Marshal(map[string]any{"Boot": value})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	disabled := map[string]any{"BootSourceOverrideEnabled": "Disabled", "BootSourceOverrideMode": "UEFI", "BootSourceOverrideTarget": "Pxe"}
	for _, tc := range []struct {
		name          string
		before, after string
		errText       string
		deployed      bool
		changedBootID bool
		systems       string
	}{
		{name: "cleared override to fresh default", before: boot(disabled, false), after: boot(nil, false), deployed: true},
		{name: "fresh default already deployed", before: boot(nil, false), after: boot(nil, false), deployed: true},
		{name: "boot order change", before: boot(disabled, false), after: boot(nil, true), errText: "effective boot settings changed", deployed: true},
		{name: "active override", before: boot(map[string]any{"BootSourceOverrideEnabled": "Once", "BootSourceOverrideTarget": "Pxe"}, false), errText: "active or unknown boot override"},
		{name: "null override", before: boot(map[string]any{"BootSourceOverrideEnabled": nil}, false), errText: "active or unknown boot override"},
		{name: "partial override", before: boot(map[string]any{"BootSourceOverrideTarget": "Pxe"}, false), errText: "active or unknown boot override"},
		{name: "host reboot", before: boot(disabled, false), after: boot(nil, false), errText: "runtime or unexpected boot setting changed", deployed: true, changedBootID: true},
		// The host system ID comes from the BMC's Systems collection, not a
		// vendor-specific constant; an ambiguous collection stops before rollout.
		{name: "ambiguous host system", before: boot(disabled, false), errText: "expected exactly one host system",
			systems: `{"Members":[{"@odata.id":"/redfish/v1/Systems/System.Embedded.1"},{"@odata.id":"/redfish/v1/Systems/2"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fakeVM := `#!/bin/sh
set -eu
shift 2
case "$1" in
  inspect)
    name=$2
    boot=original
    if [ -f "$TEST_DIR/deployed" ] && [ "$TEST_CHANGED_BOOT" = true ] && [ "$name" = nico-local-host-3 ]; then boot=rebooted; fi
    printf '{"id":"%s","name":"%s","state":"running","runtime":{"boot_id":"%s","generation":1}}\n' "$name" "$name" "$boot"
    ;;
  shell)
    shift 3
    if [ "$1" = curl ]; then
      while [ "$#" -gt 1 ]; do shift; done
      case "$1" in
        */BootOptions) printf '{"Members":[{"@odata.id":"/Boot0000"},{"@odata.id":"/Boot0001"}]}\n' ;;
        */redfish/v1/Systems) cat "$TEST_DIR/systems.json" ;;
        */redfish/v1/Systems/System.Embedded.1) if [ -f "$TEST_DIR/deployed" ]; then cat "$TEST_DIR/after.json"; else cat "$TEST_DIR/before.json"; fi ;;
        */redfish/v1/Systems/*) echo "unexpected system read: $1" >&2; exit 22 ;;
        *) if [ -f "$TEST_DIR/deployed" ]; then cat "$TEST_DIR/after.json"; else cat "$TEST_DIR/before.json"; fi ;;
      esac
    else
      touch "$TEST_DIR/deployed"
      printf 'BMC artifact verified\n'
    fi
    ;;
  *) exit 99 ;;
esac
`
			systems := tc.systems
			if systems == "" {
				systems = `{"Members":[{"@odata.id":"/redfish/v1/Systems/System.Embedded.1"}]}`
			}
			for name, content := range map[string]string{"upgrade.sh": string(script), "vm": fakeVM, "before.json": tc.before, "after.json": tc.after, "systems.json": systems} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0700); err != nil {
					t.Fatal(err)
				}
			}
			changed := "false"
			if tc.changedBootID {
				changed = "true"
			}
			command := exec.Command("sh", filepath.Join(dir, "upgrade.sh"))
			command.Env = append(os.Environ(), "VM_BIN="+filepath.Join(dir, "vm"), "VM_STATE_DIR="+dir,
				"TEST_DIR="+dir, "TMPDIR="+dir, "TEST_CHANGED_BOOT="+changed,
				"NICO_LOCAL_BMC_NUMBERS=3", "NICO_LOCAL_BMC_ROLES=host", "NICO_LOCAL_ALLOW_HOST_NETWORK_REARM=false",
				"NICO_LOCAL_BMC_IMAGE=registry/bmc@sha256:"+strings.Repeat("a", 64))
			output, runErr := command.CombinedOutput()
			if tc.errText == "" {
				if runErr != nil || !strings.Contains(string(output), `"verified":true`) {
					t.Fatalf("expected verified rollout: %v\n%s", runErr, output)
				}
			} else if runErr == nil || !strings.Contains(string(output), tc.errText) || !strings.Contains(string(output), "evidence retained at") {
				t.Fatalf("expected preserved failure %q: %v\n%s", tc.errText, runErr, output)
			}
			_, deployedErr := os.Stat(filepath.Join(dir, "deployed"))
			if (deployedErr == nil) != tc.deployed {
				t.Fatalf("deployment ran=%v, expected=%v", deployedErr == nil, tc.deployed)
			}
			evidence, err := filepath.Glob(filepath.Join(dir, "nico-bmc-image-upgrade.*"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.errText == "" && len(evidence) != 0 {
				t.Fatal("successful rollout left temporary evidence")
			}
			if tc.errText != "" {
				if len(evidence) != 1 {
					t.Fatalf("failure evidence directories: %v", evidence)
				}
				if tc.systems != "" {
					// Host system discovery fails before any boot evidence is read.
					return
				}
				for _, name := range []string{"nico-local-host-bmc-3.before.json", "nico-local-host-bmc-3.before.effective-boot.json"} {
					if _, err := os.Stat(filepath.Join(evidence[0], name)); err != nil {
						t.Fatal(err)
					}
				}
				if tc.deployed {
					for _, name := range []string{"nico-local-host-bmc-3.after.json", "nico-local-host-bmc-3.after.effective-boot.json", "protected.before.jsonl", "protected.after.jsonl"} {
						if _, err := os.Stat(filepath.Join(evidence[0], name)); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
		})
	}
}
