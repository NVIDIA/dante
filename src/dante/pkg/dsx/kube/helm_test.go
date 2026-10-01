// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type validatingPostRenderRunner struct{}

func (validatingPostRenderRunner) Run(context.Context, []byte, ...string) ([]byte, error) {
	return nil, errors.New("expected post-renderer transport")
}

func (validatingPostRenderRunner) RunHelmWithKustomize(_ context.Context, _, _ []byte, args ...string) ([]byte, error) {
	command, err := helmKustomizeCommand(args, false)
	return []byte(command), err
}

func TestHelmPostRendererWithExplicitKubeconfig(t *testing.T) {
	client := NewWithRunner(validatingPostRenderRunner{}, "/tmp/config with spaces", false)
	command, err := client.HelmWithKustomize(context.Background(), nil, nil, "template", "rms", "/chart")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(command), "'helm' 'template' 'rms' '/chart' '--kubeconfig' '/tmp/config with spaces'") {
		t.Fatalf("missing Helm operation or connection options: %s", command)
	}
}

func TestHelmPostRendererAppliesBeforeOutputAndCleansSecrets(t *testing.T) {
	for _, tool := range []string{"helm", "kubectl"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is required for the real Helm post-renderer test")
		}
	}
	chart := t.TempDir()
	if err := os.Mkdir(filepath.Join(chart, "templates"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, contents := range map[string]string{
		"Chart.yaml": "apiVersion: v2\nname: test\nversion: 0.1.0\n",
		"templates/deployment.yaml": `apiVersion: apps/v1
kind: Deployment
metadata:
  name: test
spec:
  strategy:
    type: RollingUpdate
    rollingUpdate: {maxSurge: 1}
  template:
    spec:
      containers:
        - name: test
          image: example.invalid/test:v1
---
apiVersion: v1
kind: Secret
metadata:
  name: test
stringData:
  token: {{ .Values.token | quote }}
`,
	} {
		if err := os.WriteFile(filepath.Join(chart, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	overlay := `apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
resources:
  - resources.yaml
patches:
  - target:
      kind: Deployment
      name: test
    patch: |-
      - op: add
        path: /spec/strategy
        value: {type: Recreate}
      - op: add
        path: /spec/template/spec/terminationGracePeriodSeconds
        value: 330
`
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "render-failure"}[fail], func(t *testing.T) {
			temp := t.TempDir()
			args := []string{"template", "test", chart, "--values", "-"}
			command, err := helmKustomizeCommand(args, false)
			if err != nil {
				t.Fatal(err)
			}
			values := "token: 'private-$(touch injected)-`literal`'\n"
			configuration := overlay
			if fail {
				configuration = "invalid: ["
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sh", "-c", command)
			cmd.Env = append(os.Environ(), "TMPDIR="+temp)
			cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString([]byte(configuration)) + "\n" + values)
			output, err := cmd.CombinedOutput()
			if (err != nil) != fail {
				t.Fatalf("Helm result: %v: %s", err, output)
			}
			if !fail {
				for _, wanted := range []string{"type: Recreate", "terminationGracePeriodSeconds: 330", "private-$(touch injected)-`literal`"} {
					if !strings.Contains(string(output), wanted) {
						t.Fatalf("missing %q: %s", wanted, output)
					}
				}
				if strings.Contains(string(output), "rollingUpdate:") {
					t.Fatal("retained incompatible rolling strategy")
				}
			}
			entries, err := os.ReadDir(temp)
			if err != nil || len(entries) != 0 {
				t.Fatalf("temporary chart secrets were not removed: %v %v", entries, err)
			}
			if strings.Contains(command, "private-") || strings.Contains(command, "value: 330") {
				t.Fatal("values/overlay appeared in shell arguments")
			}
		})
	}
}

func TestHelmPostRendererUsesMicroK8sAndGuardsExecution(t *testing.T) {
	command, err := helmKustomizeCommand([]string{"template", "rms", "/chart"}, true)
	if err != nil || !strings.Contains(command, "helm3") || !strings.Contains(command, "kustomize") || strings.Count(command, "microk8s") != 2 {
		t.Fatalf("missing bundled tools: %s %v", command, err)
	}
	client := NewWithRunner(runnerFunc(func(context.Context, []byte, ...string) ([]byte, error) {
		t.Fatal("dry-run/cancellation must not execute Helm")
		return nil, nil
	}), "", true)
	if _, err := client.HelmWithKustomize(context.Background(), nil, nil, "template", "rms", "/chart"); err != nil {
		t.Fatal(err)
	}
	client.DryRun = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.HelmWithKustomize(ctx, nil, nil, "template", "rms", "/chart"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	for _, args := range [][]string{nil, {"uninstall", "rms"}, {"template", "rms", "--post-renderer=custom"}, {"template", "bad\x00path"}} {
		if _, err := helmKustomizeCommand(args, false); err == nil {
			t.Fatalf("accepted invalid invocation %q", args)
		}
	}
}
