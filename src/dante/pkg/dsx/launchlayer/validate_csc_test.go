// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nicotypes "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
)

func TestCSCValidationHelperPodSelection(t *testing.T) {
	for _, tt := range []struct {
		name                   string
		selection              nicotypes.HelperPodImage
		secretType, sqlFailure string
		wantFailure            bool
		wantPods               int
	}{
		{name: "default", wantPods: 2},
		{name: "mirror", selection: nicotypes.HelperPodImage{Image: "nvcr.io/example/team/postgres:verified", PullSecretName: "runtime-pulls"}, secretType: "kubernetes.io/dockerconfigjson", wantPods: 2},
		{name: "missing-secret", selection: nicotypes.HelperPodImage{Image: "nvcr.io/example/team/postgres:verified", PullSecretName: "runtime-pulls"}, wantFailure: true},
		{name: "wrong-secret-type", selection: nicotypes.HelperPodImage{Image: "nvcr.io/example/team/postgres:verified", PullSecretName: "runtime-pulls"}, secretType: "Opaque", wantFailure: true},
		{name: "sql-failure", sqlFailure: "1", wantFailure: true, wantPods: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			record := filepath.Join(dir, "pods.jsonl")
			stub := `#!/usr/bin/env python3
import base64,json,os,sys
args=sys.argv[1:]
assert args[:3]==['kubectl','-n','launchlayer-csc'],args
if args[3:5]==['get','pods']:
 if '--no-headers' in args: print('service-0 1/1 Running 0 10s')
elif args[3:5]==['get','secret']:
 if args[-1]=='jsonpath={.type}':
  value=os.environ.get('SECRET_TYPE','')
  if not value:sys.exit(1)
  print(value,end='')
 elif args[-1]=='jsonpath={.data.password}':print(base64.b64encode(b'fixture-only').decode(),end='')
 else:print('credentials')
elif args[3]=='run':
 with open(os.environ['POD_RECORD'],'a') as f:f.write(json.dumps(args)+'\n')
 if os.environ.get('SQL_FAILURE'):sys.exit(1)
 print('(1 row)')
else:raise AssertionError(args)
`
			if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
				t.Fatal(err)
			}
			environment, err := nico.NewClient("").WithHelperPodImage(tt.selection).HelperPodEnvironment("postgres:16-alpine", nil)
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-euo", "pipefail", "-c", validateLaunchLayerCSCScript)
			command.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "POD_RECORD="+record, "SECRET_TYPE="+tt.secretType, "SQL_FAILURE="+tt.sqlFailure)
			for key, value := range environment {
				command.Env = append(command.Env, key+"="+value)
			}
			output, err := command.CombinedOutput()
			if (err != nil) != tt.wantFailure {
				t.Fatalf("err=%v output=%s", err, output)
			}
			if tt.wantFailure && strings.Contains(string(output), "All checks passed.") {
				t.Fatalf("failure passed: %s", output)
			}
			raw, err := os.ReadFile(record)
			if os.IsNotExist(err) && tt.wantPods == 0 {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) != tt.wantPods {
				t.Fatalf("got %d Pods, want %d: %s", len(lines), tt.wantPods, raw)
			}
			for i, line := range lines {
				var args []string
				if err = json.Unmarshal([]byte(line), &args); err != nil {
					t.Fatal(err)
				}
				expectedName := []string{"psql-settings-validate", "psql-tenant-mgmt-validate"}[i]
				if args[4] != expectedName {
					t.Fatal(args)
				}
				foundImage, foundOverrides := false, false
				for _, arg := range args {
					if arg == "--image="+environment["DANTE_HELPER_IMAGE"] {
						foundImage = true
					}
					if strings.HasPrefix(arg, "--overrides=") {
						var overrides struct {
							Spec struct {
								ImagePullSecrets []struct{ Name string } `json:"imagePullSecrets"`
							}
						}
						if err = json.Unmarshal([]byte(strings.TrimPrefix(arg, "--overrides=")), &overrides); err != nil {
							t.Fatal(err)
						}
						if tt.selection.PullSecretName == "" {
							foundOverrides = len(overrides.Spec.ImagePullSecrets) == 0
						} else {
							foundOverrides = len(overrides.Spec.ImagePullSecrets) == 1 && overrides.Spec.ImagePullSecrets[0].Name == tt.selection.PullSecretName
						}
					}
				}
				if !foundImage || !foundOverrides {
					t.Fatalf("selected image/credentials missing from real Pod command: %v", args)
				}
			}
		})
	}
}
