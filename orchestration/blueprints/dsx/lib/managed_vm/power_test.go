// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package managed_vm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPowerTargetsExactRuntimeIdentityWithoutNICo(t *testing.T) {
	for _, test := range []struct{ state, action, command string }{
		{"stopped", "start", "start"}, {"running", "stop", "stop"},
		{"running", "restart", "restart"}, {"running", "pause", "pause"},
		{"frozen", "resume", "unpause"},
	} {
		t.Run(test.action, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "bin"), 0700); err != nil {
				t.Fatal(err)
			}
			log := filepath.Join(dir, "action")
			script := "#!/bin/sh\nset -eu\ntest \"$1\" = --state-dir\ntest \"$2\" = '" + filepath.Join(dir, "state") + "'\ntest \"$XDG_RUNTIME_DIR\" = '" + dir + "'\nif [ \"$3\" = ps ]; then\n printf '%s' '{\"machines\":[{\"id\":\"owned-id\",\"name\":\"restored-host\",\"state\":\"" + test.state + "\"}]}'\nelse\n test \"$#\" -eq 4\n printf '%s:%s' \"$3\" \"$4\" > '" + log + "'\nfi\n"
			if err := os.WriteFile(filepath.Join(dir, "bin", "vm"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			enabled := true
			config := Config{PowerEnabled: &enabled, WorkingDirectory: dir, RuntimeDirectory: dir}
			request := PowerRequest{MachineID: "owned-id", Name: "restored-host", Action: test.action}
			for _, bad := range []PowerRequest{
				{MachineID: "another-id", Name: request.Name, Action: test.action},
				{MachineID: request.MachineID, Name: "replaced-host", Action: test.action},
				{MachineID: request.MachineID, Name: request.Name, Action: "kill"},
				{MachineID: request.MachineID, Name: request.Name, Action: "start; echo bad"},
			} {
				if err := Power(context.Background(), config, bad); err == nil {
					t.Fatal("accepted invalid target or action", bad)
				}
				if _, err := os.Stat(log); !os.IsNotExist(err) {
					t.Fatal("invalid request invoked a mutation")
				}
			}
			if err := Power(context.Background(), config, request); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(log)
			if err != nil || string(body) != test.command+":owned-id" {
				t.Fatal(string(body), err)
			}
		})
	}
}

func TestPowerDisabledDoesNotContactRuntime(t *testing.T) {
	err := Power(context.Background(), Config{}, PowerRequest{MachineID: "host", Name: "host", Action: "stop"})
	if err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatal(err)
	}
}
