// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os/exec"
	"strings"
	"testing"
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
		`vm rm --force "$machine"`,
		`vm stack up --force -f "$NICO_LOCAL_VM_MANIFEST"`,
		`vm machine detach-config-drive "$machine"`,
		`prev == "-machine"`,
		`if [ -f "$phase_dir/deploy-complete" ]`,
		`if [ -f "$phase_dir/stack-images-input.sha256" ]`,
		"DANTE_HOST_QEMU_$number=",
	} {
		if !strings.Contains(script, required) {
			t.Errorf("recreate-hosts.sh lacks %q", required)
		}
	}
	if strings.Contains(script, "stack down") {
		t.Error("recreate-hosts.sh must never tear the stack down")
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
