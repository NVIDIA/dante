// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestCDICredentialsRemainSeparateFromPrivateKubeVirtImages(t *testing.T) {
	for _, prefix := range []string{"", "nvcr.io/org/public-mirror"} {
		t.Run(prefix, func(t *testing.T) {
			kv, cdi, cr, err := virtualizationManifests(TenantVirtualizationRequest{
				PullSecretName: "private-kubevirt", CDIPullSecretName: "public-cdi",
				CDIImageRepositoryPrefix: prefix,
			})
			assert.NilError(t, err)
			assert.Equal(t, kv, strings.ReplaceAll(kubevirtOperatorManifest, "DANTE_PULL_SECRET_NAME", "private-kubevirt"))
			for _, manifest := range []string{cdi, cr} {
				values := manifestScalars(t, manifest)
				assert.Assert(t, values["public-cdi"])
				assert.Assert(t, !values["private-kubevirt"])
			}
		})
	}
}

func TestInvalidCDISecretFailsBeforeStaging(t *testing.T) {
	invocations, actions := hostQEMUTestExecution(t, "dry-run")
	err := InstallTenantVirtualization(nico.NewClient(""), TenantVirtualizationRequest{CDIPullSecretName: "bad/secret"})
	assert.ErrorContains(t, err, "invalid CDI pull secret name")
	for _, path := range []string{invocations, actions} {
		_, err := os.Stat(path)
		assert.Assert(t, os.IsNotExist(err))
	}
}

func TestCDISecretPreflightAndCredentialIsolation(t *testing.T) {
	for _, test := range []struct {
		name, selected, key, badNamespace, badKind string
		wantFailure                                bool
	}{
		{name: "separate secret with private key", selected: "public-cdi", key: "test-private-key"},
		{name: "separate secret without private key", selected: "public-cdi"},
		{name: "missing cdi secret", selected: "public-cdi", key: "test-private-key", badNamespace: "cdi", badKind: "missing", wantFailure: true},
		{name: "wrong cdi secret type", selected: "public-cdi", key: "test-private-key", badNamespace: "cdi", badKind: "Opaque", wantFailure: true},
		{name: "golden namespace empty credential", selected: "public-cdi", key: "test-private-key", badNamespace: "default", badKind: "empty", wantFailure: true},
		{name: "inherited key behavior", key: "test-private-key"},
		{name: "inherited existing secret"},
	} {
		t.Run(test.name, func(t *testing.T) {
			directory := t.TempDir()
			calls := filepath.Join(directory, "calls.jsonl")
			kubeconfig := filepath.Join(directory, "tenant.conf")
			assert.NilError(t, os.WriteFile(kubeconfig, []byte("test configuration"), 0600))
			stub := `#!/usr/bin/env python3
import json,os,sys
a=sys.argv[1:]
if "apply" in a and "-" in a: sys.stdin.read()
with open(os.environ["TEST_CALLS"],"a") as output: output.write(json.dumps(a)+"\n")
if "get" in a and "secret" in a:
    ns=a[a.index("-n")+1]
    problem=os.environ["TEST_BAD_KIND"] if ns==os.environ["TEST_BAD_NAMESPACE"] else ""
    if problem=="missing": sys.exit(1)
    print(json.dumps({"type":"Opaque" if problem=="Opaque" else "kubernetes.io/dockerconfigjson","data":{} if problem=="empty" else {".dockerconfigjson":"e30="}}))
elif "get" in a and ("kubevirt" in a or "cdi" in a): print("Deployed")
elif "create" in a: print("kind: TestResource")
`
			assert.NilError(t, os.WriteFile(filepath.Join(directory, "kubectl"), []byte(stub), 0700))
			req := TenantVirtualizationRequest{PullSecretName: "private-kubevirt", CDIPullSecretName: test.selected}
			script := strings.Replace(kubevirtCDIScript, "tenant_kubeconfig="+tenantKubeconfigExpr, "tenant_kubeconfig=\"${TEST_TENANT_CONFIG}\"", 1)
			command := exec.Command("bash", "-c", script)
			command.Env = append(os.Environ(),
				"PATH="+directory+":"+os.Getenv("PATH"), "TEST_CALLS="+calls, "TEST_TENANT_CONFIG="+kubeconfig,
				"TEST_BAD_NAMESPACE="+test.badNamespace, "TEST_BAD_KIND="+test.badKind,
				"DANTE_KUBEVIRT_NAMESPACE=kubevirt", "DANTE_CDI_NAMESPACE=cdi", "DANTE_GOLDEN_NAMESPACE=default",
				"DANTE_PULL_SECRET_NAME="+req.PullSecretName, "DANTE_CDI_PULL_SECRET_NAME="+req.cdiPullSecretName(),
				"DANTE_CDI_EXISTING_SECRET_ONLY="+strconv.FormatBool(req.cdiPullSecretName() != req.PullSecretName),
				"DANTE_NGC_LAUNCHLAYER_API_KEY="+test.key, "DANTE_CDI_MIRROR_ENABLED=true", "DANTE_TIMEOUT_SECONDS=10")
			output, err := command.CombinedOutput()
			if (err != nil) != test.wantFailure {
				t.Fatalf("unexpected execution result %v: %s", err, output)
			}
			if test.wantFailure {
				assert.Assert(t, strings.Contains(string(output), "PRECONDITION FAILED: CDI requires Docker registry secret"))
			}
			data, err := os.ReadFile(calls)
			assert.NilError(t, err)
			created := map[string]bool{}
			validated := map[string]bool{}
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				var args []string
				assert.NilError(t, json.Unmarshal([]byte(line), &args))
				joined := strings.Join(args, " ")
				if strings.Contains(joined, " apply ") {
					assert.Assert(t, !test.wantFailure, "invalid CDI secret caused cluster mutations")
					if test.selected != "" {
						assert.Assert(t, validated["cdi"] && validated["default"], "operators changed before both CDI secrets were verified")
					}
				}
				for index, arg := range args {
					if arg != "-n" {
						continue
					}
					ns := args[index+1]
					if strings.Contains(joined, " get secret "+req.cdiPullSecretName()+" ") {
						validated[ns] = true
					}
					if strings.Contains(joined, " create secret docker-registry ") {
						created[ns] = true
						assert.Assert(t, strings.Contains(joined, "docker-registry private-kubevirt "))
						if test.selected != "" {
							assert.Equal(t, ns, "kubevirt", "private credential escaped KubeVirt namespace")
						}
					}
				}
			}
			if test.wantFailure {
				assert.Equal(t, len(created), 0)
			} else if test.key != "" {
				want := 3
				if test.selected != "" {
					want = 1
				}
				assert.Equal(t, len(created), want)
			} else {
				assert.Equal(t, len(created), 0)
			}
		})
	}
}
