// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestEventBusValidationPassesImageAndSecretThroughNestedShell(t *testing.T) {
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	stub := `#!/bin/sh
case "$*" in
 *'get secret'*) printf kubernetes.io/dockerconfigjson ;;
 *) printf '%s\n' "$@" > "$ARG_FILE"; echo Published ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "curl"), []byte("#!/bin/sh\nprintf '{\"access_token\":\"fixture-token\"}'\n"), 0755); err != nil {
		t.Fatal(err)
	}
	start := strings.Index(validateEventBusScript, `echo "== OAuth2`)
	end := strings.Index(validateEventBusScript[start:], `echo "== NICo`) + start
	if start < 0 || end < start {
		t.Fatal("OAuth validation block missing")
	}
	prefix := nico.HelperPodShell + "\nkeycloak_client_secret() { echo fixture-secret; }\ncheck() { shift; \"$@\"; }\n"
	env, err := nico.NewClient("").WithHelperPodImage(nicotypes.HelperPodImage{Image: "nvcr.io/org/team/nats-box:verified", PullSecretName: "runtime-pulls"}).HelperPodEnvironment("ignored:default", nil)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-eu", "-c", prefix+validateEventBusScript[start:end])
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "ARG_FILE="+record, "SECRETS_DIR=/unused", "KC=microk8s kubectl", "KC_HOST=keycloak.invalid", "KC_BASE=http://keycloak.invalid")
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	raw, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	image, secret := false, false
	for _, arg := range strings.Split(string(raw), "\n") {
		if arg == "--image="+env["DANTE_HELPER_IMAGE"] {
			image = true
		}
		if strings.HasPrefix(arg, "--overrides=") {
			var v map[string]any
			if err = json.Unmarshal([]byte(strings.TrimPrefix(arg, "--overrides=")), &v); err != nil {
				t.Fatalf("invalid override argument %q: %v", arg, err)
			}
			secret = v["spec"].(map[string]any)["imagePullSecrets"].([]any)[0].(map[string]any)["name"] == "runtime-pulls"
		}
	}
	if !image || !secret {
		t.Fatalf("helper selection not preserved through bash: %s", raw)
	}
}
