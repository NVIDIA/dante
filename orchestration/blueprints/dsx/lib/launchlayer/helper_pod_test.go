// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"gopkg.in/yaml.v3"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNATSStreamPodUsesSelectedImageAndNamespaceSecret(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pod.yaml")
	stub := `#!/bin/sh
[ "$1 $2 $3" = "kubectl apply -f" ] || exit 1
cp "$4" "$POD_COPY"
`
	if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	start := strings.Index(runNATSStreamsPodScript, "POD_FILE=\"$(mktemp)\"")
	end := strings.Index(runNATSStreamsPodScript[start:], "microk8s kubectl -n event-bus-csc wait") + start
	if start < 0 || end < start {
		t.Fatal("Pod generation section missing")
	}
	env, err := nico.NewClient("").WithHelperPodImage(nicotypes.HelperPodImage{Image: "nvcr.io/org/team/nats-box:verified", PullSecretName: "runtime-pulls"}).HelperPodEnvironment("ignored:default", nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-eu", "-c", runNATSStreamsPodScript[start:end])
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "POD_COPY="+target, "DANTE_STREAM_JOB_NAME=streams", "DANTE_STREAM_CONFIGMAP_NAME=script", "CLIENT_SECRET=fixture-only")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	var pod struct {
		Metadata struct{ Namespace string }
		Spec     struct {
			ImagePullSecrets []struct{ Name string } `yaml:"imagePullSecrets"`
			Containers       []struct {
				Image   string
				Command []string
			}
		}
	}
	if err = yaml.Unmarshal(raw, &pod); err != nil {
		t.Fatal(err)
	}
	if pod.Metadata.Namespace != "event-bus-csc" || pod.Spec.Containers[0].Image != env["DANTE_HELPER_IMAGE"] || pod.Spec.ImagePullSecrets[0].Name != "runtime-pulls" {
		t.Fatalf("unexpected Pod: %s", raw)
	}
	if strings.Join(pod.Spec.Containers[0].Command, " ") != "/bin/sh /scripts/create-nats-streams.sh" {
		t.Fatal("stream command changed")
	}
}

func TestPostgresCheckCommandsUseSameHelperSelection(t *testing.T) {
	for _, test := range []struct{ name, script, namespace string }{{"dh", applyCNPGResourcesScript, "launchlayer-dh"}, {"csc", applyCSCResourcesScript, "cnpg-shared"}} {
		t.Run(test.name, func(t *testing.T) {
			var command string
			for _, line := range strings.Split(test.script, "\n") {
				if strings.Contains(line, `run "$CHECK_POD"`) {
					command = line
					break
				}
			}
			if command == "" {
				t.Fatal("credential-check Pod command absent")
			}
			dir := t.TempDir()
			record := filepath.Join(dir, "args")
			if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$ARG_FILE\"\n"), 0755); err != nil {
				t.Fatal(err)
			}
			env, err := nico.NewClient("").WithHelperPodImage(nicotypes.HelperPodImage{Image: "nvcr.io/org/team/postgres:verified", PullSecretName: "runtime-pulls"}).HelperPodEnvironment("ignored:default", nil)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-eu", "-c", command)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "ARG_FILE="+record, "CHECK_POD=cnpg-password-sync-wait")
			for k, v := range env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			raw, err := os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			args := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if args[2] != test.namespace {
				t.Fatal(args)
			}
			foundImage, foundOverrides := false, false
			for _, arg := range args {
				if arg == "--image="+env["DANTE_HELPER_IMAGE"] {
					foundImage = true
				}
				if strings.HasPrefix(arg, "--overrides=") {
					var v map[string]any
					if err = json.Unmarshal([]byte(strings.TrimPrefix(arg, "--overrides=")), &v); err != nil {
						t.Fatal(err)
					}
					foundOverrides = v["spec"].(map[string]any)["imagePullSecrets"].([]any)[0].(map[string]any)["name"] == "runtime-pulls"
				}
			}
			if !foundImage || !foundOverrides {
				t.Fatal(args)
			}
		})
	}
}
