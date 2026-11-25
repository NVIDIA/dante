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
