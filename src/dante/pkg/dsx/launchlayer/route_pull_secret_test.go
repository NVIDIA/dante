// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package launchlayer

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRoutePostRendererProducesKubernetesYAMLWithEmptyHelmDocuments(t *testing.T) {
	// Helm leaves empty documents for disabled templates. Check the resource
	// stream and, when installed, Helm's real parser: PyYAML alone accepts
	// "--- null", which Helm rejects.
	input := `---
# Disabled template.
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: controller
  labels: {app.kubernetes.io/instance: inventory}
spec:
  selector:
    matchLabels: {app: controller}
  template:
    metadata:
      labels: {app: controller}
    spec:
      imagePullSecrets: [{name: private-vmaas}]
      initContainers: [{name: tenant-route, image: 'nvcr.io/org/router:1'}]
      containers: [{name: controller, image: 'nvcr.io/org/controller:1'}]
---
# Another disabled template.
---
apiVersion: v1
kind: Secret
metadata: {name: unrelated}
data: {opaque: unchanged}
---
`
	cmd := exec.Command("python3", "scripts/dpf_route_pull_secret.py", "route-dsx", "nvcr.io/org/router:1")
	cmd.Stdin = strings.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("renderer failed: %v: %s", err, output)
	}
	decoder := yaml.NewDecoder(strings.NewReader(string(output)))
	var kinds []string
	for {
		var document map[string]any
		err := decoder.Decode(&document)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("cannot parse renderer output: %v", err)
		}
		kind, ok := document["kind"].(string)
		if !ok {
			t.Fatal("renderer emitted a document without a Kubernetes resource")
		}
		kinds = append(kinds, kind)
	}
	if strings.Join(kinds, ",") != "Deployment,Secret" {
		t.Fatalf("renderer lost or reordered resources: %v", kinds)
	}
	t.Run("Helm parser", func(t *testing.T) {
		helm, err := exec.LookPath("helm")
		if err != nil {
			t.Skip("Helm is not installed; resource stream assertions still ran")
		}
		chart := t.TempDir()
		if err := os.Mkdir(filepath.Join(chart, "templates"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(chart, "Chart.yaml"), []byte("apiVersion: v2\nname: route-regression\nversion: 0.1.0\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(chart, "templates", "rendered.yaml"), output, 0600); err != nil {
			t.Fatal(err)
		}
		if result, err := exec.Command(helm, "lint", "--strict", chart).CombinedOutput(); err != nil {
			t.Fatalf("Helm rejected renderer output: %v: %s", err, result)
		}
	})
}

func TestRoutePostRendererPreservesPrivateSecretsAndCleansUp(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "helm failure"}[fail], func(t *testing.T) {
			dir := t.TempDir()
			fake := `#!/usr/bin/env python3
import json, os, pathlib, subprocess, sys
if sys.argv[1]=='status':
 print(json.dumps({'info':{'status':'deployed'}})); sys.exit(0)
a=sys.argv[1:]; renderer=a[a.index('--post-renderer')+1]
args=[a[i+1] for i,x in enumerate(a) if x=='--post-renderer-args']
pathlib.Path(os.environ['RENDERER_PATH']).write_text(renderer)
assert pathlib.Path(renderer).stat().st_mode & 0o777 == 0o700
docs='''apiVersion: apps/v1
kind: Deployment
metadata:
  name: controller
  labels: {app.kubernetes.io/instance: inventory}
spec:
  template:
    spec:
      imagePullSecrets: [{name: private-vmaas}, {name: caller-existing}]
      initContainers: [{name: tenant-route, image: 'nvcr.io/org/router:1'}]
---
apiVersion: v1
kind: Secret
metadata: {name: unrelated}
data: {opaque: unchanged}
'''
p=subprocess.run([renderer,*args],input=docs.encode(),capture_output=True)
if p.returncode: sys.stderr.buffer.write(p.stderr); sys.exit(p.returncode)
import yaml
items=list(yaml.safe_load_all(p.stdout)); assert items[0]['spec']['template']['spec']['imagePullSecrets']==[{'name':'private-vmaas'},{'name':'caller-existing'},{'name':'route-dsx'}]
assert items[1]=={'apiVersion':'v1','kind':'Secret','metadata':{'name':'unrelated'},'data':{'opaque':'unchanged'}}
pathlib.Path(os.environ['RENDERER_PROOF']).write_text('preserved')
sys.exit(int(os.environ['HELM_FAIL']))
`
			if err := os.WriteFile(filepath.Join(dir, "helm"), []byte(fake), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "microk8s"), []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
				t.Fatal(err)
			}
			script, env := launchLayerReleaseScript(release{name: "inventory", namespace: "launchlayer-dh", chartRef: "fixture/chart", routePullSecret: "route-dsx", routeImage: "nvcr.io/org/router:1"})
			cmd := exec.Command("bash", "-euo", "pipefail", "-c", script)
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "RENDERER_PATH="+filepath.Join(dir, "renderer-path"), "RENDERER_PROOF="+filepath.Join(dir, "proof"), "HELM_FAIL="+map[bool]string{false: "0", true: "1"}[fail])
			for k, v := range env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			output, err := cmd.CombinedOutput()
			if (err != nil) != fail {
				t.Fatalf("release result %v: %s", err, output)
			}
			if proof, e := os.ReadFile(filepath.Join(dir, "proof")); e != nil || string(proof) != "preserved" {
				t.Fatalf("renderer not exercised: %v %s", e, output)
			}
			p, e := os.ReadFile(filepath.Join(dir, "renderer-path"))
			if e != nil {
				t.Fatal(e)
			}
			if _, e = os.Stat(filepath.Dir(strings.TrimSpace(string(p)))); !os.IsNotExist(e) {
				t.Fatal("private renderer directory not removed")
			}
		})
	}
}

func TestRoutePostRendererRejectsWrongScopeWithoutManifestLeak(t *testing.T) {
	for _, document := range []string{
		"kind: Secret\ndata: {private: do-not-print-fixture}\n",
		"kind: Deployment\nmetadata: {namespace: foreign, labels: {app.kubernetes.io/instance: inventory}}\nspec: {template: {spec: {initContainers: [{name: tenant-route, image: 'nvcr.io/org/router:1'}]}}}\n",
		"malformed: [do-not-print-fixture\n",
	} {
		cmd := exec.Command("python3", "scripts/dpf_route_pull_secret.py", "route-dsx", "nvcr.io/org/router:1")
		cmd.Stdin = strings.NewReader(document)
		output, err := cmd.CombinedOutput()
		if err == nil || strings.Contains(string(output), "do-not-print-fixture") || !strings.Contains(string(output), "cannot attach") {
			t.Fatalf("unsafe renderer result: %v %s", err, output)
		}
	}
}
