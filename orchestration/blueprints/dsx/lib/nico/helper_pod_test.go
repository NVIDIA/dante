// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/json"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHelperPodSelectionPreservesDefaultsAndScopesOverrides(t *testing.T) {
	original := NewClient("")
	env, err := original.HelperPodEnvironment("postgres:16-alpine", nil)
	if err != nil {
		t.Fatal(err)
	}
	if env["DANTE_HELPER_IMAGE"] != "postgres:16-alpine" || env["DANTE_HELPER_PULL_SECRETS_JSON"] != "[]" {
		t.Fatal(env)
	}
	var pod map[string]any
	if err = json.Unmarshal([]byte(env["DANTE_HELPER_POD_OVERRIDES"]), &pod); err != nil {
		t.Fatal(err)
	}
	if len(pod["spec"].(map[string]any)) != 0 {
		t.Fatal("default overrides must preserve service-account credential behavior")
	}
	input := map[string]string{"caller": "retained"}
	image := "nvcr.io/org/team/postgres@sha256:" + strings.Repeat("a", 64)
	selected := original.WithHelperPodImage(nicotypes.HelperPodImage{Image: image, PullSecretName: "runtime-pulls"})
	env, err = selected.HelperPodEnvironment("postgres:16-alpine", input)
	if err != nil {
		t.Fatal(err)
	}
	if env["DANTE_HELPER_IMAGE"] != image || env["caller"] != "retained" || len(input) != 1 {
		t.Fatal(env, input)
	}
	if err = json.Unmarshal([]byte(env["DANTE_HELPER_POD_OVERRIDES"]), &pod); err != nil {
		t.Fatal(err)
	}
	if pod["spec"].(map[string]any)["imagePullSecrets"].([]any)[0].(map[string]any)["name"] != "runtime-pulls" {
		t.Fatal(pod)
	}
	env, _ = original.HelperPodEnvironment("natsio/nats-box:latest", nil)
	if env["DANTE_HELPER_IMAGE"] != "natsio/nats-box:latest" || env["DANTE_HELPER_PULL_SECRET_NAME"] != "" {
		t.Fatal("client option escaped its scope")
	}
}

func TestHelperPodSelectionRejectsShellAndYAMLInjection(t *testing.T) {
	for _, image := range []string{"repo/image:tag\nnext: field", "repo/image:$(id)", "repo/image:tag\"", "repo/image:tag extra"} {
		if _, err := NewClient("").WithHelperPodImage(nicotypes.HelperPodImage{Image: image}).HelperPodEnvironment("default:v1", nil); err == nil {
			t.Fatalf("accepted unsafe image %q", image)
		}
	}
	for _, secret := range []string{"runtime/pulls", "pulls\nnext: bad", "$(id)", strings.Repeat("a", 254)} {
		if _, err := NewClient("").WithHelperPodImage(nicotypes.HelperPodImage{PullSecretName: secret}).HelperPodEnvironment("default:v1", nil); err == nil {
			t.Fatalf("accepted invalid secret name %q", secret)
		}
	}
}

func TestHelperPodSecretChecksActualNamespaceWithoutReadingCredentials(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	stub := `#!/bin/sh
printf '%s\n' "$@" > "$CALL_LOG"
[ "$MODE" != missing ] || exit 1
[ "$MODE" != wrong ] || { printf Opaque; exit 0; }
printf kubernetes.io/dockerconfigjson
`
	if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"valid", "missing", "wrong"} {
		cmd := exec.Command("bash", "-eu", "-c", HelperPodShell+"\ndante_check_helper_pull_secret cnpg-shared\n")
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "CALL_LOG="+log, "MODE="+mode, "DANTE_HELPER_PULL_SECRET_NAME=runtime-pulls")
		out, err := cmd.CombinedOutput()
		if (err == nil) != (mode == "valid") {
			t.Fatalf("mode %s: %v %s", mode, err, out)
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "kubectl\n-n\ncnpg-shared\nget\nsecret\nruntime-pulls\n-o\njsonpath={.type}\n" {
			t.Fatalf("unexpected credential lookup: %s", data)
		}
	}
}
