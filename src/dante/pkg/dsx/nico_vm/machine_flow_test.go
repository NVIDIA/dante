// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestDefaultManagedHostTopologyMatchesNicoLocalIdentity(t *testing.T) {
	hosts := DefaultManagedHostTopology()
	if len(hosts) != 3 {
		t.Fatalf("topology has %d hosts, want 3", len(hosts))
	}
	wantMACs := []string{"02:00:00:01:00:04", "02:00:00:02:00:04", "02:00:00:03:00:04"}
	wantDPUBMCMACs := []string{"02:00:00:01:00:01", "02:00:00:02:00:01", "02:00:00:03:00:01"}
	wantChassis := []string{"020000010004", "020000020004", "020000030004"}
	wantDPUs := []string{"MT020000010003", "MT020000020003", "MT020000030003"}
	for index, host := range hosts {
		if host.Number != index+1 || host.BMCMACAddress != wantMACs[index] || host.DPUBMCMACAddress != wantDPUBMCMACs[index] || host.ChassisSerial != wantChassis[index] || host.DPUSerial != wantDPUs[index] {
			t.Errorf("host %d identity = %#v", index+1, host)
		}
	}
	hosts[0].HostName = "changed"
	if DefaultManagedHostTopology()[0].HostName == "changed" {
		t.Fatal("DefaultManagedHostTopology returned shared mutable state")
	}
}

func TestMachineFlowVMActionsSupportDryRun(t *testing.T) {
	useDryRun(t)
	client := NewClient(nil)
	if err := client.RearmDPUs(RearmDPUsRequest{WorkingDirectory: "/home/devtech1/nico/vm", DPUNumbers: []int{1, 2, 3}}); err != nil {
		t.Fatal(err)
	}
	if err := client.RearmHosts(RearmHostsRequest{WorkingDirectory: "/home/devtech1/nico/vm", HostNumbers: []int{1, 2, 3}}); err != nil {
		t.Fatal(err)
	}
	agent, err := client.ObserveDPUAgent("/home/devtech1/nico/vm", 2)
	if err != nil || !agent.Ready || agent.MachineID != "dry-run-dpu-machine-2" {
		t.Fatalf("DPU observation = %#v, %v", agent, err)
	}
	before, err := client.ObserveHostBoot("/home/devtech1/nico/vm", 1, "")
	if err != nil || before.BootID != "dry-run-boot-before" {
		t.Fatalf("before boot observation = %#v, %v", before, err)
	}
	after, err := client.ObserveHostBoot("/home/devtech1/nico/vm", 1, before.BootID)
	if err != nil || !after.Ready || after.BootID == before.BootID {
		t.Fatalf("after boot observation = %#v, %v", after, err)
	}
}

func TestRearmVMsPassEveryRequiredImageEnvironment(t *testing.T) {
	previousMode := dante_exec.DefaultExecMode
	previousRecordFile := dante_exec.DefaultRecordFile
	dante_exec.DefaultExecMode = "dry-run"
	recordPath := filepath.Join(t.TempDir(), "actions.jsonl")
	dante_exec.DefaultRecordFile = recordPath
	t.Cleanup(func() {
		dante_exec.DefaultExecMode = previousMode
		dante_exec.DefaultRecordFile = previousRecordFile
	})

	if err := NewClient(nil).RearmDPUs(RearmDPUsRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		DPUNumbers:       []int{2, 3},
	}); err != nil {
		t.Fatal(err)
	}
	if err := NewClient(nil).RearmHosts(RearmHostsRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		HostNumbers:      []int{2, 3},
	}); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(recordPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"NICO_LOCAL_MACHINE_COUNT",
		"NICO_LOCAL_BMC_IMAGE",
		"NICO_LOCAL_DPU_AGENT_IMAGE",
		"NICO_LOCAL_DHCP_SERVER_IMAGE",
	} {
		if !strings.Contains(string(content), name) {
			t.Errorf("rearm dry-run record is missing required image environment %s", name)
		}
	}
}

func TestWaitForDPUDiscoveryDryRunReturnsOnlySelectedDPUs(t *testing.T) {
	useDryRun(t)
	observations, err := NewClient(nil).WaitForDPUDiscovery(DPUDiscoveryRequest{
		WorkingDirectory: "/home/devtech1/nico/vm",
		DPUNumbers:       []int{3, 1, 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(observations) != 2 || observations[0].Number != 3 || observations[1].Number != 1 {
		t.Fatalf("unexpected DPU discovery observations: %#v", observations)
	}
	for _, observation := range observations {
		if !observation.Ready || observation.MachineInterfaceID == "" {
			t.Fatalf("DPU discovery observation was not ready: %#v", observation)
		}
	}
}

func TestMachineFlowVMRejectsOutOfRangeMachines(t *testing.T) {
	useDryRun(t)
	client := NewClient(nil)
	if _, err := client.ObserveDPUAgent("/home/devtech1/nico/vm", 100); err == nil {
		t.Fatal("ObserveDPUAgent accepted machine 100")
	}
	if err := client.RearmDPUs(RearmDPUsRequest{WorkingDirectory: "/home/devtech1/nico/vm", DPUNumbers: []int{0}}); err == nil {
		t.Fatal("RearmDPUs accepted machine 0")
	}
	if err := client.RearmHosts(RearmHostsRequest{WorkingDirectory: "/home/devtech1/nico/vm", HostNumbers: []int{0}}); err == nil {
		t.Fatal("RearmHosts accepted machine 0")
	}
}

func TestManagedHostTopologyForCountPartitionsOnboarding(t *testing.T) {
	hosts := ManagedHostTopologyForCount(5, 2)
	if len(hosts) != 5 {
		t.Fatalf("topology has %d hosts, want 5", len(hosts))
	}
	for index, host := range hosts {
		wantForced := index < 2
		if host.Number != index+1 || host.ForceInjected != wantForced {
			t.Errorf("host %d = %#v, want force-injected=%t", index+1, host, wantForced)
		}
	}
	if hosts[4].BMCMACAddress != "02:00:00:05:00:04" || hosts[4].DPUSerial != "MT020000050003" {
		t.Fatalf("fifth host identity = %#v", hosts[4])
	}
}
