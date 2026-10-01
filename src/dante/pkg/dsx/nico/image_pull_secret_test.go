// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestImagePullSecretSSHExitStatusAndStdinCredential(t *testing.T) {
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	for _, status := range []uint32{0, 37} {
		t.Run(fmt.Sprintf("exit-%d", status), func(t *testing.T) {
			sshClient, capture := newMachineATronCaptureSSHClient(t, status)
			key := "ssh-stdin-only-ngc-key-$literal-'quote"
			completed := make(chan error, 1)
			go func() {
				completed <- NewRemoteClient(sshClient, "/remote/explicit-kubeconfig").EnsureImagePullSecret("launch-layer", "dante-dsx-registry", key)
			}()
			var err error
			select {
			case err = <-completed:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for remote image-pull secret result")
			}
			if (err != nil) != (status != 0) {
				t.Fatalf("SSH exit %d returned %v; remote creation failure must propagate", status, err)
			}
			if err != nil && (!strings.Contains(err.Error(), "prepare DSX image-pull secret launch-layer/dante-dsx-registry failed") || strings.Contains(err.Error(), key)) {
				t.Fatalf("remote failure omitted context or exposed credential: %v", err)
			}
			var execution machineATronSSHExecution
			select {
			case execution = <-capture:
			case <-time.After(5 * time.Second):
				t.Fatal("timed out waiting for SSH transport capture")
			}
			if execution.err != nil {
				t.Fatal(execution.err)
			}
			var request map[string]string
			if err := json.Unmarshal(execution.stdin, &request); err != nil {
				t.Fatalf("SSH stdin did not contain the credential request: %v", err)
			}
			want := map[string]string{"namespace": "launch-layer", "name": "dante-dsx-registry", "key": key}
			if !reflect.DeepEqual(request, want) {
				t.Fatal("SSH stdin request has incorrect destination or credential")
			}
			for _, forbidden := range []string{key, base64.StdEncoding.EncodeToString([]byte(key)), base64.StdEncoding.EncodeToString([]byte("$oauthtoken:" + key))} {
				if strings.Contains(execution.command, forbidden) {
					t.Fatal("credential appeared in SSH command instead of stdin")
				}
			}
			if !strings.Contains(execution.command, "exec python3 -c") || !strings.Contains(execution.command, "/remote/explicit-kubeconfig") || !strings.Contains(execution.command, "unset NGC_CLI_API_KEY NGC_PERSONAL_API_KEY DANTE_NGC_API_KEY DSX_NVCR_KEY DANTE_DSX_NGC_KEY") {
				t.Fatal("SSH command lost credential isolation or configured Kubernetes context")
			}
		})
	}
}

type imagePullSecretCall struct {
	Args       []string          `json:"args"`
	Env        map[string]string `json:"env"`
	Document   map[string]any    `json:"document"`
	Kubeconfig string            `json:"kubeconfig"`
}

const fakeImagePullKubectl = `#!/usr/bin/env python3
import json, os, pathlib, sys
state = pathlib.Path(os.environ['PULL_SECRET_TEST_STATE'])
arguments = sys.argv[1:]
assert arguments.pop(0) == '--request-timeout=30s'
document = json.load(sys.stdin) if arguments[:3] in (['create', '-f', '-'], ['replace', '-f', '-']) else None
aliases = ('NGC_CLI_API_KEY', 'NGC_PERSONAL_API_KEY', 'DANTE_NGC_API_KEY', 'DSX_NVCR_KEY', 'DANTE_DSX_NGC_KEY')
with (state/'calls.jsonl').open('a') as log:
    log.write(json.dumps({'args': arguments, 'document': document,
        'env': {name: os.environ[name] for name in aliases if name in os.environ},
        'kubeconfig': os.environ.get('KUBECONFIG', '')})+'\n')
if arguments[:2] == ['get', 'namespace']:
    if (state/'namespace-exists').exists(): print('namespace/'+arguments[2])
elif arguments[:2] == ['create', 'namespace']:
    (state/'namespace-exists').touch()
elif arguments[:2] == ['get', 'secret']:
    if (state/'existing.json').exists(): print((state/'existing.json').read_text())
elif document is not None:
    if (state/'fail-write').exists():
        import base64
        config = json.loads(base64.b64decode(document['data']['.dockerconfigjson']))
        credential = base64.b64decode(config['auths']['nvcr.io']['auth']).decode()
        print(credential)
        print(credential, file=sys.stderr)
        sys.exit(9)
    (state/'result.json').write_text(json.dumps(document))
else:
    sys.exit(10)
`

func imagePullSecretFixture(t *testing.T, namespaceExists bool, existing map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(fakeImagePullKubectl), 0755); err != nil {
		t.Fatal(err)
	}
	if namespaceExists {
		if err := os.WriteFile(filepath.Join(dir, "namespace-exists"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if existing != nil {
		data, err := json.Marshal(existing)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "existing.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("PULL_SECRET_TEST_STATE", dir)
	previous := danteexec.DefaultExecMode
	danteexec.DefaultExecMode = "standard"
	t.Cleanup(func() { danteexec.DefaultExecMode = previous })
	return dir
}

func imagePullSecretCalls(t *testing.T, dir string) []imagePullSecretCall {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "calls.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var calls []imagePullSecretCall
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var call imagePullSecretCall
		if err := json.Unmarshal([]byte(line), &call); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, call)
	}
	return calls
}

func ownedImagePullSecret() map[string]any {
	return map[string]any{
		"apiVersion": "v1", "kind": "Secret", "type": "kubernetes.io/dockerconfigjson",
		"metadata": map[string]any{
			"name": "dante-dsx-registry", "namespace": "launch-layer", "resourceVersion": "783", "uid": "owned-secret",
			"labels":      map[string]any{"app.kubernetes.io/managed-by": "dante-dsx-images", "keep": "label"},
			"annotations": map[string]any{"keep": "annotation"},
		},
		"data": map[string]any{".dockerconfigjson": "old-value"},
	}
}

func TestImagePullSecretCreateAndOwnedReplace(t *testing.T) {
	for _, mode := range []string{"new-namespace", "existing-namespace", "owned-secret"} {
		t.Run(mode, func(t *testing.T) {
			var existing map[string]any
			if mode == "owned-secret" {
				existing = ownedImagePullSecret()
			}
			dir := imagePullSecretFixture(t, mode != "new-namespace", existing)
			key := "test-key-'\"-$value"
			for _, variable := range []string{"NGC_CLI_API_KEY", "NGC_PERSONAL_API_KEY", "DANTE_NGC_API_KEY", "DSX_NVCR_KEY", "DANTE_DSX_NGC_KEY"} {
				t.Setenv(variable, key)
			}
			t.Setenv("KUBECONFIG", "/ambient/kubeconfig")
			if err := NewClient("/selected/kubeconfig").EnsureImagePullSecret("launch-layer", "dante-dsx-registry", key); err != nil {
				t.Fatal(err)
			}
			calls := imagePullSecretCalls(t, dir)
			operation := "create"
			if existing != nil {
				operation = "replace"
			}
			want := [][]string{{"get", "namespace", "launch-layer", "--ignore-not-found", "-o", "name"}}
			if mode == "new-namespace" {
				want = append(want, []string{"create", "namespace", "launch-layer"})
			}
			want = append(want, []string{"get", "secret", "dante-dsx-registry", "-n", "launch-layer", "--ignore-not-found", "-o", "json"}, []string{operation, "-f", "-"})
			if len(calls) != len(want) {
				t.Fatalf("unexpected kubectl call count: %d", len(calls))
			}
			for i, call := range calls {
				if !reflect.DeepEqual(call.Args, want[i]) || strings.Contains(strings.Join(call.Args, " "), key) {
					t.Fatalf("unexpected or credential-bearing argv: %#v", call.Args)
				}
				if len(call.Env) != 0 || call.Kubeconfig != "/selected/kubeconfig" {
					t.Fatalf("credential aliases or wrong kubeconfig reached kubectl: env=%v kubeconfig=%s", call.Env, call.Kubeconfig)
				}
				if i != len(calls)-1 && call.Document != nil {
					t.Fatal("credential document was sent to a read command")
				}
			}
			secret := calls[len(calls)-1].Document
			metadata := secret["metadata"].(map[string]any)
			if metadata["name"] != "dante-dsx-registry" || metadata["namespace"] != "launch-layer" || secret["type"] != "kubernetes.io/dockerconfigjson" {
				t.Fatalf("wrong secret destination/type: %v", metadata)
			}
			if existing != nil && !reflect.DeepEqual(metadata, existing["metadata"]) {
				t.Fatal("owned update lost resourceVersion, UID, labels, or annotations")
			}
			if existing == nil && metadata["resourceVersion"] != nil {
				t.Fatal("new secret supplied an invented resourceVersion")
			}
			if metadata["labels"].(map[string]any)["app.kubernetes.io/managed-by"] != "dante-dsx-images" {
				t.Fatal("secret missing dedicated Dante ownership")
			}
			data := secret["data"].(map[string]any)
			if len(data) != 1 {
				t.Fatal("unexpected secret data fields")
			}
			raw, err := base64.StdEncoding.DecodeString(data[".dockerconfigjson"].(string))
			if err != nil {
				t.Fatal(err)
			}
			var dockerConfig struct {
				Auths map[string]struct {
					Auth string `json:"auth"`
				} `json:"auths"`
			}
			if err := json.Unmarshal(raw, &dockerConfig); err != nil {
				t.Fatal(err)
			}
			auth, err := base64.StdEncoding.DecodeString(dockerConfig.Auths["nvcr.io"].Auth)
			if err != nil || len(dockerConfig.Auths) != 1 || string(auth) != "$oauthtoken:"+key {
				t.Fatal("incorrect NVCR registry authentication data")
			}
		})
	}
}

func TestImagePullSecretRefusesUnownedOrOperatorOwnedSecret(t *testing.T) {
	for _, mode := range []string{"unowned", "vso-managed", "owner-reference", "wrong-type"} {
		t.Run(mode, func(t *testing.T) {
			existing := ownedImagePullSecret()
			metadata := existing["metadata"].(map[string]any)
			switch mode {
			case "unowned":
				delete(metadata, "labels")
			case "vso-managed":
				metadata["labels"] = map[string]any{"app.kubernetes.io/managed-by": "HashiCorp Vault Secrets Operator"}
			case "owner-reference":
				metadata["ownerReferences"] = []any{map[string]any{"apiVersion": "secrets.hashicorp.com/v1beta1", "kind": "VaultStaticSecret", "name": "nvcr-secret", "uid": "operator-uid"}}
			case "wrong-type":
				existing["type"] = "Opaque"
			}
			dir := imagePullSecretFixture(t, true, existing)
			if err := NewClient("").EnsureImagePullSecret("launch-layer", "dante-dsx-registry", "test-key"); err == nil {
				t.Fatal("expected ownership/type refusal")
			}
			for _, call := range imagePullSecretCalls(t, dir) {
				if call.Args[0] != "get" || call.Document != nil {
					t.Fatalf("refused secret was mutated: %v", call.Args)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, "result.json")); !os.IsNotExist(err) {
				t.Fatal("refused secret produced an update")
			}
		})
	}
}

func TestImagePullSecretRejectsInvalidInputWithoutProcess(t *testing.T) {
	dir := imagePullSecretFixture(t, true, nil)
	for _, namespace := range []string{"", "UPPER", "bad_name", "bad.name", "-bad", "bad-", strings.Repeat("a", 64)} {
		if err := NewClient("").EnsureImagePullSecret(namespace, "dante-dsx-registry", "test-key"); err == nil {
			t.Fatalf("accepted invalid namespace %q", namespace)
		}
	}
	if err := NewClient("").EnsureImagePullSecret("launch-layer", "custom-registry-secret", "test-key"); err == nil {
		t.Fatal("custom secret name must remain operator-managed")
	}
	for _, key := range []string{"", " \t ", "key\nsecond", "key\x00second", "key\rsecond"} {
		if err := NewClient("").EnsureImagePullSecret("launch-layer", "dante-dsx-registry", key); err == nil {
			t.Fatal("accepted invalid credential")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "calls.jsonl")); !os.IsNotExist(err) {
		t.Fatal("invalid input executed kubectl")
	}
}

func TestImagePullSecretDryRunDoesNotConnectOrExposeCredential(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"python3", "kubectl"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\ntouch \"$PULL_SECRET_TEST_STATE/process-ran\"\nexit 99\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("PULL_SECRET_TEST_STATE", dir)
	previous, previousRecord := danteexec.DefaultExecMode, danteexec.DefaultRecordFile
	t.Cleanup(func() { danteexec.DefaultExecMode, danteexec.DefaultRecordFile = previous, previousRecord })
	danteexec.DefaultExecMode = "dry-run"
	danteexec.DefaultRecordFile = filepath.Join(dir, "actions.jsonl")
	key := "never-log-this-test-ngc-key"
	for _, client := range []Client{NewClient(""), NewRemoteClient(nil, "/remote/kubeconfig")} {
		if err := client.EnsureImagePullSecret("launch-layer", "dante-dsx-registry", key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "process-ran")); !os.IsNotExist(err) {
		t.Fatal("dry-run executed a process")
	}
	record, err := os.ReadFile(danteexec.DefaultRecordFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(record), key) || strings.Contains(string(record), base64.StdEncoding.EncodeToString([]byte("$oauthtoken:"+key))) || strings.Count(string(record), "prepare DSX image-pull secret") != 2 {
		t.Fatalf("unsafe or missing dry-run metadata: %s", record)
	}
}

func TestImagePullSecretWriteFailureDoesNotExposeCredential(t *testing.T) {
	dir := imagePullSecretFixture(t, true, nil)
	if err := os.WriteFile(filepath.Join(dir, "fail-write"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	key := "write-failure-secret-test-key"
	capture, err := os.Create(filepath.Join(dir, "captured-output"))
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = capture, capture
	err = NewClient("").EnsureImagePullSecret("launch-layer", "dante-dsx-registry", key)
	os.Stdout, os.Stderr = stdout, stderr
	if closeErr := capture.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err == nil || strings.Contains(err.Error(), key) {
		t.Fatalf("unsafe or missing write failure: %v", err)
	}
	output, readErr := os.ReadFile(capture.Name())
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(output) != 0 {
		t.Fatal("credential-bearing kubectl output reached the caller")
	}
}
