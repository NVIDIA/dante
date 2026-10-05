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

func TestDHValidationHelperPods(t *testing.T) {
	postgres := nicotypes.HelperPodImage{Image: "nvcr.io/example/team/postgres:verified", PullSecretName: "sql-pulls"}
	http := nicotypes.HelperPodImage{Image: "nvcr.io/example/team/http:verified", PullSecretName: "http-pulls"}
	for _, tt := range []struct {
		name                   string
		postgres, http         nicotypes.HelperPodImage
		missing, wrong, failed string
		wantFailure            bool
		wantPods               int
	}{
		{name: "defaults", wantPods: 3},
		{name: "separate-mirrors-and-secrets", postgres: postgres, http: http, wantPods: 3},
		{name: "missing-sql-secret", postgres: postgres, http: http, missing: "sql-pulls", wantFailure: true},
		{name: "missing-http-secret", postgres: postgres, http: http, missing: "http-pulls", wantFailure: true},
		{name: "wrong-http-secret-type", postgres: postgres, http: http, wrong: "http-pulls", wantFailure: true},
		{name: "http-request-failed", failed: "inventory-validate", wantFailure: true, wantPods: 3},
		{name: "sql-request-failed", failed: "psql-validate", wantFailure: true, wantPods: 3},
		{name: "migration-check-failed", failed: "psql-migrate-validate", wantFailure: true, wantPods: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			record := filepath.Join(dir, "pods.jsonl")
			stub := `#!/usr/bin/env python3
import base64,json,os,sys
args=sys.argv[1:]
if args[:2]==['kubectl','get']:
 assert args[2]=='crd',args
 print('present');sys.exit()
assert args[:2]==['kubectl','-n'],args
ns=args[2];verb=args[3]
if verb=='get':
 resource=args[4]
 if resource=='pods':
  if '--no-headers' in args:print('service-0 1/1 Running 0 10s')
  else:print('service-0')
 elif resource=='secret':
  if args[-1]=='jsonpath={.type}':
   assert ns=='launchlayer-dh',args
   if args[5]==os.environ.get('MISSING_SECRET'):sys.exit(1)
   print('Opaque' if args[5]==os.environ.get('WRONG_SECRET') else 'kubernetes.io/dockerconfigjson')
  else:print(base64.b64encode(b'fixture-only').decode())
 elif resource=='cluster':print('Cluster in healthy state')
 elif resource.startswith('database.'):print('true')
 else:raise AssertionError(args)
elif verb=='run':
 assert ns=='launchlayer-dh',args
 with open(os.environ['POD_RECORD'],'a') as f:f.write(json.dumps(args)+'\n')
 name=args[4]
 if name==os.environ.get('FAILED_POD'):sys.exit(1)
 print({'inventory-validate':'{"machines":[{"id":"fixture"}]}','psql-validate':'(1 row)','psql-migrate-validate':'t'}[name])
elif verb=='logs':print('Starting workers\nallocator runtime started\nstarting HTTP server')
elif verb=='exec':pass
else:raise AssertionError(args)
`
			if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte(stub), 0755); err != nil {
				t.Fatal(err)
			}
			environment, err := dhValidationHelperEnvironment(nico.NewClient("").WithHelperPodImage(tt.postgres), tt.http)
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command("bash", "-euo", "pipefail", "-c", validateLaunchLayerDHScript)
			command.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "POD_RECORD="+record, "MISSING_SECRET="+tt.missing, "WRONG_SECRET="+tt.wrong, "FAILED_POD="+tt.failed)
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
				if err := json.Unmarshal([]byte(line), &args); err != nil {
					t.Fatal(err)
				}
				prefix := "DANTE_HELPER_"
				if i == 0 {
					prefix = "DANTE_HTTP_HELPER_"
				}
				for _, expected := range []string{"--image=" + environment[prefix+"IMAGE"], "--overrides=" + environment[prefix+"POD_OVERRIDES"]} {
					found := false
					for _, arg := range args {
						found = found || arg == expected
					}
					if !found {
						t.Fatalf("Pod %s missing %s: %v", args[4], expected, args)
					}
				}
			}
		})
	}
}

func TestDHValidationRejectsInvalidHelperSelection(t *testing.T) {
	for _, http := range []bool{false, true} {
		client := nico.NewClient("")
		selection := nicotypes.HelperPodImage{Image: "invalid image"}
		if !http {
			client = client.WithHelperPodImage(selection)
			selection = nicotypes.HelperPodImage{}
		}
		if _, err := dhValidationHelperEnvironment(client, selection); err == nil {
			t.Fatalf("invalid helper image accepted (http=%v)", http)
		}
	}
}
