// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dsx_os_sim

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func readAsset(t *testing.T, name string) string {
	t.Helper()
	content, err := assets.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func readonlyValue(t *testing.T, content, file, name, pattern string) string {
	t.Helper()
	match := regexp.MustCompile(`(?m)^readonly ` + name + `=(` + pattern + `)$`).FindStringSubmatch(content)
	if match == nil {
		t.Fatalf("%s has no readonly %s", file, name)
	}
	return match[1]
}

// UPSTREAM.md records the vmctl and vmctl-library pins of dsx-site.sh, the VM source archive digest and the native
// QEMU build of the lock.
func TestVMSourcePinsAgree(t *testing.T) {
	site := readAsset(t, "assets/dsx-site.sh")
	upstream := readAsset(t, "assets/site/UPSTREAM.md")
	vmctl := readonlyValue(t, site, "dsx-site.sh", "VMCTL_PIN", "[0-9a-f]{40}")
	library := readonlyValue(t, site, "dsx-site.sh", "VMCTL_LIBRARY_PIN", "[0-9a-f]{40}")
	var lock struct {
		NativeQemu struct {
			BuildID string `json:"buildId"`
		} `json:"nativeQemu"`
	}
	if err := json.Unmarshal([]byte(readAsset(t, "assets/site/native-devices-arm64.lock.json")), &lock); err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(lock.NativeQemu.BuildID) {
		t.Fatalf("native QEMU build ID %q is not a SHA-256", lock.NativeQemu.BuildID)
	}
	source := readonlyValue(t, site, "dsx-site.sh", "VM_SOURCE_SHA256", "[0-9a-f]{64}")
	for _, want := range []string{vmctl, library, source, lock.NativeQemu.BuildID} {
		if !strings.Contains(upstream, "`"+want+"`") {
			t.Errorf("UPSTREAM.md does not record %s", want)
		}
	}
}

func readStack(t *testing.T) map[string]map[string]any {
	t.Helper()
	var stack struct {
		VMs map[string]map[string]any `yaml:"vms"`
	}
	if err := yaml.Unmarshal([]byte(readAsset(t, "assets/site/stack-arm64.yaml")), &stack); err != nil {
		t.Fatal(err)
	}
	if len(stack.VMs) == 0 {
		t.Fatal("stack-arm64.yaml has no vms")
	}
	return stack.VMs
}

// vmctl #318 removed max_nic_slots: the pinned vmctl rejects a stack that sets it.
func TestStackUsesNoRemovedVMFields(t *testing.T) {
	for name, vm := range readStack(t) {
		if _, ok := vm["max_nic_slots"]; ok {
			t.Errorf("%s sets max_nic_slots, which vmctl removed", name)
		}
	}
}

// The five host BMCs force a GracefulRestart that their host ignores (a host at its UEFI shell) after 4 minutes, below
// the vm daemon's 5-minute graceful shutdown timeout, so the restart is forced while it still runs. No other guest
// sets it, so the DPU BMCs leave GracefulRestart unchanged.
func TestHostBMCsForceAStalledGracefulRestart(t *testing.T) {
	hosts := map[string]bool{"csc-host-bmc": true, "dhs-host-bmc": true, "dh-host-bmc": true, "dh2-host-bmc": true,
		"dh3-host-bmc": true}
	found := 0
	for name, vm := range readStack(t) {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		force, set := spec.Env["VM_BMC_GRACEFUL_RESTART_FORCE_AFTER"]
		switch {
		case hosts[name] || spec.Env["BMC_MACHINE_ROLE"].Value == "host":
			found++
			if !hosts[name] || spec.Env["BMC_MACHINE_ROLE"].Value != "host" || force.Value != "4m" {
				t.Errorf("%s: VM_BMC_GRACEFUL_RESTART_FORCE_AFTER = %q, want 4m on a host BMC", name, force.Value)
			}
		case set:
			t.Errorf("%s is not a host BMC but sets VM_BMC_GRACEFUL_RESTART_FORCE_AFTER", name)
		}
	}
	if found != len(hosts) {
		t.Errorf("found %d host BMCs, want the %d named ones", found, len(hosts))
	}
}

// NICo sends GracefulRestart to an HPE BMC when it wants a hard restart. The host BMCs of the three data hall units
// (dh, dh2, dh3) run it as ForceRestart, so a request that arrives while the host is in firmware or in the disk image
// writer does not stay pending and restart the host later. run-bmc.sh refuses the setting on a profile that is not
// HPE. No other guest sets it: the dhs and csc host BMCs keep the graceful restart, for hosts with a data volume.
func TestDataHallHostBMCsRunGracefulRestartAsForceRestart(t *testing.T) {
	const setting = "BMC_HPE_ILO5_LEGACY_GRACEFUL_RESTART"
	hosts := map[string]bool{"dh-host-bmc": true, "dh2-host-bmc": true, "dh3-host-bmc": true}
	found := 0
	for name, vm := range readStack(t) {
		var spec struct {
			Env map[string]struct {
				Value string `yaml:"value"`
			} `yaml:"env"`
		}
		encoded, err := yaml.Marshal(vm)
		if err != nil {
			t.Fatal(err)
		}
		if err := yaml.Unmarshal(encoded, &spec); err != nil {
			t.Fatal(err)
		}
		legacy, set := spec.Env[setting]
		switch {
		case hosts[name]:
			found++
			if legacy.Value != "true" {
				t.Errorf("%s: %s = %q, want true on a data hall host BMC", name, setting, legacy.Value)
			}
			if spec.Env["BMC_MACHINE_ROLE"].Value != "host" ||
				!strings.HasPrefix(spec.Env["BMC_HARDWARE_PROFILE"].Value, "hpe_") {
				t.Errorf("%s: %s needs a host BMC with an hpe_* profile, got role %q and profile %q", name, setting,
					spec.Env["BMC_MACHINE_ROLE"].Value, spec.Env["BMC_HARDWARE_PROFILE"].Value)
			}
		case set:
			t.Errorf("%s is not a data hall host BMC but sets %s", name, setting)
		}
	}
	if found != len(hosts) {
		t.Errorf("found %d data hall host BMCs, want the %d named ones", found, len(hosts))
	}
}
