// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	launchtypes "github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer/types"
)

func testSandboxImage() launchtypes.SandboxImage {
	return launchtypes.SandboxImage{ClusterNodeProfile: "nke-worker:1.0.0", Image: "nvcr.io/org/team/pause:3.10.2", Architecture: "arm64", ArchiveURL: "http://192.168.49.201:8080/public/blobs/internal/pause.oci.tar", ArchiveSHA256: strings.Repeat("a", 64)}
}

func TestSandboxImageExtendsOnlySelectedWorkerProfile(t *testing.T) {
	original, err := SettingsPatchPayload()
	if err != nil {
		t.Fatal(err)
	}
	unchanged, err := settingsPatchWithSandbox(original, launchtypes.SandboxImage{})
	if err != nil || string(unchanged) != string(original) {
		t.Fatal("empty sandbox options changed settings")
	}
	selection := testSandboxImage()
	updated, err := settingsPatchWithSandbox(original, selection)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(updated, &after); err != nil {
		t.Fatal(err)
	}
	profile := func(doc map[string]any) map[string]any {
		return doc["cluster_node_profiles"].(map[string]any)[selection.ClusterNodeProfile].(map[string]any)
	}
	oldScript := profile(before)["pre_join_script"].(string)
	newScript := profile(after)["pre_join_script"].(string)
	if !strings.HasPrefix(newScript, oldScript) || !strings.Contains(newScript, "sandbox image imported and configured before worker join") {
		t.Fatal("existing readiness script lost or image preparation absent")
	}
	profile(after)["pre_join_script"] = oldScript
	if !reflect.DeepEqual(before, after) {
		t.Fatal("sandbox selection changed another setting or profile")
	}
	command := exec.Command("bash", "-n")
	command.Stdin = strings.NewReader(newScript)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("invalid pre-join script: %v\n%s", err, output)
	}
	for _, mutate := range []func(*launchtypes.SandboxImage){
		func(c *launchtypes.SandboxImage) { c.ClusterNodeProfile = "missing" },
		func(c *launchtypes.SandboxImage) { c.ArchiveURL = "http://key:secret@host/archive" },
		func(c *launchtypes.SandboxImage) { c.ArchiveURL = "http://host/archive?token=secret" },
		func(c *launchtypes.SandboxImage) { c.ArchiveSHA256 = "bad" },
		func(c *launchtypes.SandboxImage) { c.Image = "pause" },
		func(c *launchtypes.SandboxImage) { c.Architecture = "" },
	} {
		c := selection
		mutate(&c)
		if _, err := settingsPatchWithSandbox(original, c); err == nil {
			t.Fatalf("invalid selection accepted: %+v", c)
		}
	}
}

func TestSettingsReadbackRejectsMissingSandboxScript(t *testing.T) {
	patch, err := SettingsPatchPayload()
	if err != nil {
		t.Fatal(err)
	}
	selection := testSandboxImage()
	patch, err = settingsPatchWithSandbox(patch, selection)
	if err != nil {
		t.Fatal(err)
	}
	sections, err := settingsPatchSections(patch)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for name, script := range map[string]string{
		"microk8s": "#!/bin/sh\ncase \"$*\" in *clusterIP*) echo 127.0.0.1;; *) echo 8080;; esac\n",
		"curl": `#!/usr/bin/env python3
import json,os,sys
if 'PATCH' in sys.argv or sys.argv[-1].endswith('/healthz'): print('200')
else:
 obj=json.loads(os.environ['DANTE_SETTINGS_PATCH'])
 if os.environ.get('BREAK_SANDBOX')=='yes': obj['cluster_node_profiles'][os.environ['DANTE_SETTINGS_SANDBOX_PROFILE']]['pre_join_script']='stale'
 print(json.dumps(obj))
`,
	} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, broken := range []bool{false, true} {
		command := exec.Command("bash", "-c", applySettingsScript)
		state := "no"
		if broken {
			state = "yes"
		}
		command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "DANTE_SETTINGS_NAMESPACE=launchlayer-csc", "DANTE_SETTINGS_SERVICE=settings-internal", "DANTE_SETTINGS_USERNAME=dante", "DANTE_SETTINGS_PATCH="+string(patch), "DANTE_SETTINGS_SECTIONS="+sections, "DANTE_SETTINGS_SANDBOX_PROFILE="+selection.ClusterNodeProfile, "BREAK_SANDBOX="+state)
		output, err := command.CombinedOutput()
		if broken && (err == nil || !strings.Contains(string(output), "exact sandbox preparation")) {
			t.Fatalf("stale profile accepted: %v\n%s", err, output)
		}
		if !broken && err != nil {
			t.Fatalf("correct settings failed: %v\n%s", err, output)
		}
	}
}

func TestSandboxImageWorkerChecks(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 required")
	}
	command := exec.Command("python3", "scripts/test_sandbox_image.py")
	command.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("sandbox archive/worker checks: %v\n%s", err, output)
	}
}

func TestSandboxPreflightFailurePropagates(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "python3"), []byte("#!/bin/sh\nexit 23\n"), 0700); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("bash", "-c", sandboxImageScript(testSandboxImage(), true))
	command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"))
	err := command.Run()
	if failure, ok := err.(*exec.ExitError); !ok || failure.ExitCode() != 23 {
		t.Fatalf("archive verifier failure was hidden: %v", err)
	}
}
