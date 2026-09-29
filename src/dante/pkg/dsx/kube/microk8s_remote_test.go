// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"strings"
	"testing"
)

func TestMicroK8sCommandSelectionPreservesArgumentsAndHostProbes(t *testing.T) {
	for _, test := range []struct {
		args       []string
		executable string
	}{
		{[]string{"kubectl", "get", "deployment", "rms"}, "'microk8s' 'kubectl' 'get' 'deployment' 'rms'"},
		{[]string{"helm", "template", "rms", "/path/with ' quote"}, "'microk8s' 'helm3' 'template' 'rms' '/path/with '\"'\"' quote'"},
		{[]string{"test", "-e", "/snap/microk8s"}, "'test' '-e' '/snap/microk8s'"},
	} {
		got, err := clusterCommandLine(test.args, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(got, "exec "+test.executable) {
			t.Fatalf("command=%s", got)
		}
	}
}

func TestExplicitKubeconfigDoesNotSelectMicroK8sTools(t *testing.T) {
	client := NewRemote(nil, "/remote/config", false)
	if client.runner.(remoteRunner).microk8s {
		t.Fatal("explicit cluster uses MicroK8s")
	}
	bundled := NewMicroK8sRemote(nil, false)
	if !bundled.runner.(remoteRunner).microk8s || bundled.kubeconfig != "" {
		t.Fatal("bundled cluster lacks MicroK8s tools")
	}
}
