// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostPXEPreservesControllerPowerAfterPreparingFabric(t *testing.T) {
	dir := t.TempDir()
	script, err := managedHostAssets.ReadFile("assets/nico-local/pxe-boot-hosts.sh")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"pxe-boot-hosts.sh":         string(script),
		"uname":                     "#!/bin/sh\necho aarch64\n",
		"configure-admin-fabric.sh": "#!/bin/sh\nprintf 'fabric %s\\n' \"$NICO_LOCAL_HOST_NUMBERS\" >> \"$TEST_LOG\"\n",
		"jq":                        "#!/bin/sh\ncat >/dev/null\necho On\n",
		"vm":                        "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_LOG\"\nprintf '{}\\n'\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	logPath := filepath.Join(dir, "commands.log")
	command := exec.Command("sh", filepath.Join(dir, "pxe-boot-hosts.sh"))
	command.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "VM_BIN="+filepath.Join(dir, "vm"),
		"VM_STATE_DIR="+dir, "NICO_LOCAL_HOST_NUMBERS=1 2", "NICO_LOCAL_PRESERVE_POWER_HOST_NUMBERS=1", "TEST_LOG="+logPath)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", output, err)
	}
	commands, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(commands), "fabric 1 2\n") {
		t.Fatalf("fabric preparation missing: %s", commands)
	}
	patches, resets := map[string]int{}, map[string]int{}
	for _, line := range strings.Split(string(commands), "\n") {
		for _, host := range []string{"nico-local-host-bmc-1", "nico-local-host-bmc-2"} {
			if strings.Contains(line, host+" ") {
				if strings.Contains(line, "--request PATCH") {
					patches[host]++
				}
				if strings.Contains(line, "--request POST") {
					resets[host]++
				}
			}
		}
	}
	if patches["nico-local-host-bmc-1"] != 2 || patches["nico-local-host-bmc-2"] != 2 || resets["nico-local-host-bmc-1"] != 0 || resets["nico-local-host-bmc-2"] != 1 {
		t.Fatalf("PXE settings or reset ownership incorrect: patches=%v resets=%v\n%s", patches, resets, commands)
	}
}
