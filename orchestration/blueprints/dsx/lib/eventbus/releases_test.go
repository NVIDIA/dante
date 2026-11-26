// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package eventbus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	nico_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// Execute the real client scripts, with only the external Helm/Kubernetes
// commands replaced. A failed prerequisite must stop before any consumers run.
const releaseCommandFixture = `#!/usr/bin/env python3
import json, pathlib, sys
root = pathlib.Path(__file__).parent
args = sys.argv[1:]
if pathlib.Path(__file__).name == 'helm':
    if args[0] == 'status':
        print('{"info":{"status":"deployed"}}')
        raise SystemExit(0)
    assert args[:2] == ['upgrade', '--install'], args
    event = 'helm:' + args[2]
else:
    assert args.pop(0) == 'kubectl', args
    if args[:2] == ['apply', '-f']:
        if args[2] == '-':
            manifest = sys.stdin.read()
            event = 'apply:gateway' if 'kind: GatewayClass' in manifest else 'apply:issuer'
        else:
            event = 'apply:' + pathlib.Path(args[2]).name
    elif args[0] == 'get':
        assert args[1:6] == ['secret', '-n', 'vault', 'vault-raft-tls', '-o'], args
        event = 'get:vault-ca'
        print('dGVzdC1jYQ==')
    else:
        assert args[0] == 'wait', args
        if args[1] == '--for=condition=Established':
            assert args[2:] == ['crd/vaultauths.secrets.hashicorp.com', 'crd/vaultstaticsecrets.secrets.hashicorp.com', '--timeout=120s'], args
            event = 'wait:vso-crds'
        else:
            assert args[1] == '--for=condition=Ready', args
            event = 'wait:' + args[2].split('/')[0] + ':' + args[args.index('-n') + 1]
with (root/'calls.jsonl').open('a') as output:
    output.write(json.dumps({'event': event, 'args': args}) + '\n')
if (root/'failure').read_text() == event:
    raise SystemExit(29)
`

type releaseCommandCall struct {
	Event string   `json:"event"`
	Args  []string `json:"args"`
}

func releaseFixture(t *testing.T, failure string) string {
	t.Helper()
	root := t.TempDir()
	for _, command := range []string{"helm", "microk8s"} {
		if err := os.WriteFile(filepath.Join(root, command), []byte(releaseCommandFixture), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "failure"), []byte(failure), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Keep temporary values/certificate files inside the test fixture.
	t.Setenv("TMPDIR", root)
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	return root
}

func releaseFixtureCalls(t *testing.T, root string) []releaseCommandCall {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []releaseCommandCall
	for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
		var call releaseCommandCall
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	return calls
}

func TestDeployReleasesPreparesCertificatesBeforeDependentCharts(t *testing.T) {
	expected := []string{
		"helm:envoy-gateway", "apply:gateway", "helm:vault-secrets-operator", "wait:vso-crds",
		"apply:namespaces.yaml", "apply:vault-auth.yaml", "get:vault-ca",
		"apply:issuer", "apply:issuer", "wait:issuer:event-bus-csc", "wait:issuer:event-bus-dh",
		"apply:certificates-csc.yaml", "apply:certificates-dh.yaml",
		"wait:certificate:event-bus-csc", "wait:certificate:event-bus-dh",
		"helm:event-bus-resources-csc", "helm:event-bus-resources-dh",
		"helm:nats-event-bus-csc", "helm:nats-event-bus-dh",
	}
	for _, failure := range []string{"", "helm:vault-secrets-operator", "wait:vso-crds", "apply:vault-auth.yaml", "get:vault-ca", "wait:issuer:event-bus-csc", "wait:certificate:event-bus-dh"} {
		name := failure
		if name == "" {
			name = "success"
		}
		t.Run(name, func(t *testing.T) {
			root := releaseFixture(t, failure)
			// Explicit chart overrides avoid writing the shared embedded-chart
			// directory, and prove custom releases retain prerequisite ordering.
			overrides := map[string]nico_types.HelmReleaseOverride{
				"event-bus-resources-csc": {Ref: "test/resources-csc", Version: "1.2.3"},
				"event-bus-resources-dh":  {Ref: "test/resources-dh", Version: "1.2.4"},
			}
			err := DeployReleases(nico.NewClient(""), overrides)
			if (err != nil) != (failure != "") {
				t.Fatalf("failure %q: %v", failure, err)
			}
			want := expected
			if failure != "" {
				for i, event := range expected {
					if event == failure {
						want = expected[:i+1]
						break
					}
				}
				context := "prepare event-bus VaultAuth and certificates"
				if failure == "helm:vault-secrets-operator" {
					context = "deploy Helm release vault-secrets-operator"
				}
				if failure == "wait:vso-crds" {
					context = "wait for Vault Secrets Operator CRDs"
				}
				if !strings.Contains(err.Error(), context) {
					t.Fatalf("missing failure context: %v", err)
				}
			}
			var got []string
			for _, call := range releaseFixtureCalls(t, root) {
				got = append(got, call.Event)
				if call.Event == "helm:event-bus-resources-csc" && (!strings.Contains(strings.Join(call.Args, " "), "test/resources-csc") || !strings.Contains(strings.Join(call.Args, " "), "--version 1.2.3")) {
					t.Fatalf("explicit chart override lost: %v", call.Args)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("release ordering/failure boundary: got %v, want %v", got, want)
			}
		})
	}
}

func TestDeployReleasesDryRunRecordsPrerequisitesWithoutExecution(t *testing.T) {
	root := releaseFixture(t, "")
	previousRecord := danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultRecordFile = previousRecord })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(root, "actions.jsonl")
	if err := DeployReleases(nico.NewClient("")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "calls.jsonl")); !os.IsNotExist(err) {
		t.Fatal("dry-run executed a Helm or Kubernetes command")
	}
	record, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, marker := range []string{"vaultauths.secrets.hashicorp.com", "vaultstaticsecrets.secrets.hashicorp.com", "waiting for Certificates to become Ready"} {
		if !strings.Contains(string(record), marker) {
			t.Fatalf("dry-run omitted prerequisite %s", marker)
		}
	}
}
