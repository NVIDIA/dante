// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os/exec"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRecreateHostsScriptContracts(t *testing.T) {
	content, err := managedHostAssets.ReadFile("assets/nico-local/recreate-hosts.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := string(content)
	for _, shell := range []string{"sh", "bash"} {
		command := exec.Command(shell, "-n")
		command.Stdin = strings.NewReader(script)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("%s -n: %v\n%s", shell, err, output)
		}
	}
	// Only the selected hosts are removed, the stack is brought up from the
	// staged manifest (never torn down), the blank-host first boot mirrors
	// run.sh, and the deploy markers are refreshed only when they exist.
	for _, required := range []string{
		`vm stack down --force -f "$NICO_LOCAL_HOSTS_MANIFEST"`,
		`/proc/$daemon_pid/environ`,
		`POSTCONDITION FAILED: $machine runs on $qemu_exe`,
		`vm stack up --force -f "$NICO_LOCAL_VM_MANIFEST"`,
		`vm machine detach-config-drive "$machine"`,
		`prev == "-machine"`,
		`if [ -f "$phase_dir/deploy-complete" ]`,
		`if [ -f "$phase_dir/stack-images-input.sha256" ]`,
		"DANTE_HOST_QEMU_$number=",
		`vm build -t nico-local/blank-host "$example_dir/blank-host"`,
		"NICO_LOCAL_EXPECT_DISK_GIB",
	} {
		if !strings.Contains(script, required) {
			t.Errorf("recreate-hosts.sh lacks %q", required)
		}
	}
	// Removal is scoped by the hosts-only manifest: never the whole stack,
	// never orphans, never `vm rm` (which refuses stack-owned machines).
	for _, forbidden := range []string{"stack down --force --remove-orphans", "vm rm ", `stack down --force -f "$NICO_LOCAL_VM_MANIFEST"`} {
		if strings.Contains(script, forbidden) {
			t.Errorf("recreate-hosts.sh must not use %q", forbidden)
		}
	}
}

func TestRecreateHostsRejectsBadSelections(t *testing.T) {
	client := Client{}
	if _, err := client.RecreateHosts(RecreateHostsRequest{WorkingDirectory: "/home/devtech1/nico/vm", Machines: 3, HostNumbers: []int{4}}); err == nil || !strings.Contains(err.Error(), "outside 1..3") {
		t.Errorf("out-of-range host accepted: %v", err)
	}
	if _, err := client.RecreateHosts(RecreateHostsRequest{WorkingDirectory: "/home/devtech1/nico/vm", Machines: 3, HostNumbers: []int{2, 2}}); err == nil || !strings.Contains(err.Error(), "selected twice") {
		t.Errorf("duplicate host accepted: %v", err)
	}
	if _, err := client.RecreateHosts(RecreateHostsRequest{WorkingDirectory: "/home/devtech1/nico/vm", Machines: 2, ForceInject: 3}); err == nil {
		t.Error("invalid partition accepted")
	}
}

func TestRenderHostStackManifestScopesToSelectedHosts(t *testing.T) {
	content, err := renderHostStackManifest([]int{2, 3}, 1, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	var manifest stackManifest
	if err := yaml.Unmarshal(content, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != "nico-local" || len(manifest.Networks) != 0 || len(manifest.Images) != 0 {
		t.Errorf("host manifest must name the stack and declare no networks or images: %+v", manifest)
	}
	if len(manifest.VMs) != 2 {
		t.Fatalf("host manifest lists %d machines, want 2", len(manifest.VMs))
	}
	for name, want := range map[string]string{"nico-local-host-2": "nico-local/blank-host", "nico-local-host-3": "nico-local/blank-host"} {
		vm, ok := manifest.VMs[name].(map[string]any)
		if !ok || vm["image"] != want {
			t.Errorf("%s = %v, want image %s", name, manifest.VMs[name], want)
		}
	}
	if _, present := manifest.VMs["nico-local-host-1"]; present {
		t.Error("unselected host-1 must not be listed")
	}
	if _, err := renderHostStackManifest(nil, 0, "arm64"); err == nil {
		t.Error("empty selection accepted")
	}
}

func TestExpectedDiskGiBDefaults(t *testing.T) {
	if expectedDiskGiB(0) != "128" || expectedDiskGiB(64) != "64" || expectedDiskGiB(-1) != "" {
		t.Errorf("expectedDiskGiB: %q %q %q", expectedDiskGiB(0), expectedDiskGiB(64), expectedDiskGiB(-1))
	}
}
