// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import "testing"

func TestDefaultManagedHostTopologyMatchesNicoLocalIdentity(t *testing.T) {
	hosts := DefaultManagedHostTopology()
	if len(hosts) != 3 {
		t.Fatalf("topology has %d hosts, want 3", len(hosts))
	}
	wantMACs := []string{"02:00:00:01:00:04", "02:00:00:02:00:04", "02:00:00:03:00:04"}
	wantChassis := []string{"020000010004", "020000020004", "020000030004"}
	wantDPUs := []string{"MT020000010003", "MT020000020003", "MT020000030003"}
	for index, host := range hosts {
		if host.Number != index+1 || host.BMCMACAddress != wantMACs[index] || host.ChassisSerial != wantChassis[index] || host.DPUSerial != wantDPUs[index] {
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

func TestMachineFlowVMRejectsOutOfRangeMachines(t *testing.T) {
	useDryRun(t)
	client := NewClient(nil)
	if _, err := client.ObserveDPUAgent("/home/devtech1/nico/vm", 4); err == nil {
		t.Fatal("ObserveDPUAgent accepted machine 4")
	}
	if err := client.RearmDPUs(RearmDPUsRequest{WorkingDirectory: "/home/devtech1/nico/vm", DPUNumbers: []int{0}}); err == nil {
		t.Fatal("RearmDPUs accepted machine 0")
	}
}
