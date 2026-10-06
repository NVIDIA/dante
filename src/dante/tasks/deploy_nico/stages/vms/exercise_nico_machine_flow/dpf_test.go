// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exercise_nico_machine_flow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/stages/vms/exercise_nico_machine_flow/types"
)

func TestDPFObservationRequiresBothPhases(t *testing.T) {
	for _, callbacks := range []*dpfObservationCallbacks{nil, {}, {wait: func(string) error {
		t.Fatal("wait must not run without final verification")
		return nil
	}}, {verify: func(string) error { return nil }}} {
		result, err := (stage{}).runDPFObservation(context.Background(), &types.Result{}, &fakeMachineFlowAPI{}, 3, callbacks)
		if err == nil || result.Passed || result.DPF.Verified {
			t.Fatalf("incomplete callbacks accepted: result=%+v error=%v", result, err)
		}
	}
}

func TestDPFObservationScriptSeparatesWaitingAndVerification(t *testing.T) {
	for _, program := range []string{"bash", "flock"} {
		if _, err := exec.LookPath(program); err != nil {
			t.Skipf("%s is required for the lifecycle script test", program)
		}
	}
	for _, test := range []struct {
		name, phase, fail string
		want              []string
		provisioned       bool
		failed            bool
	}{
		{name: "wait retains enrollment checks", phase: "wait", want: []string{"wait"}},
		{name: "verify preserves both validators", phase: "verify", want: []string{"verify-dpf", "verify"}, provisioned: true},
		{name: "wait failure", phase: "wait", fail: "wait", want: []string{"wait"}, failed: true},
		{name: "firmware failure", phase: "verify", fail: "verify-dpf", want: []string{"verify-dpf"}, failed: true},
		{name: "stack failure", phase: "verify", fail: "verify", want: []string{"verify-dpf", "verify"}, failed: true},
		{name: "unknown phase", phase: "unknown", failed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			working := t.TempDir()
			runtime := filepath.Join(working, "dpf", "runtime")
			source := filepath.Join(runtime, "source")
			example := filepath.Join(source, "examples", "nico-local-dpf")
			for _, dir := range []string{filepath.Join(source, "dante"), example, filepath.Join(runtime, "cni")} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path, data string, mode os.FileMode) {
				t.Helper()
				if err := os.WriteFile(path, []byte(data), mode); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(runtime, ".dante-owned"), runtime, 0o600)
			write(filepath.Join(runtime, "environment"), "", 0o600)
			write(filepath.Join(runtime, "deployed"), "", 0o600)
			write(filepath.Join(runtime, "cni", "cni-cluster.ref"), "registry.invalid/owned-cni@sha256:fixture", 0o600)
			for name, path := range map[string]string{
				"wait":       filepath.Join(source, "dante", "wait.sh"),
				"verify-dpf": filepath.Join(example, "verify-dpf.sh"),
				"verify":     filepath.Join(example, "verify.sh"),
			} {
				write(path, "#!/bin/sh\nset -eu\necho "+name+" >>\"$TEST_EVENTS\"\n[ \"$TEST_FAIL\" != "+name+" ]\n", 0o700)
			}
			events := filepath.Join(working, "events")
			cmd := exec.Command("bash", "-c", observeDPFScript)
			cmd.Env = append(os.Environ(), "DANTE_DPF_WORKING_DIRECTORY="+working,
				"DANTE_DPF_OBSERVATION_PHASE="+test.phase, "TEST_EVENTS="+events, "TEST_FAIL="+test.fail)
			output, err := cmd.CombinedOutput()
			if (err != nil) != test.failed {
				t.Fatalf("script result=%v want failure=%v output=%s", err, test.failed, output)
			}
			observed, err := os.ReadFile(events)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if !slices.Equal(strings.Fields(string(observed)), test.want) {
				t.Fatalf("phase calls=%q want=%q", observed, test.want)
			}
			_, err = os.Stat(filepath.Join(runtime, "provisioned"))
			if (err == nil) != test.provisioned {
				t.Fatalf("provisioned marker result=%v want=%v", err, test.provisioned)
			}
		})
	}
}
