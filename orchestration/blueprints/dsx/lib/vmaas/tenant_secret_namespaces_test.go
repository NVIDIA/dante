// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	"os/exec"
	"testing"

	imagetypes "github.com/nvidia/dante/src/dante/pkg/dsx/vmaas/types"
)

func TestTenantSecretNamespacesValidateBeforeBootstrap(t *testing.T) {
	for _, test := range []struct {
		secret     string
		namespaces []string
		valid      bool
	}{
		{"", nil, true},
		{"mirror-images", nil, true},
		{"", []string{"cdi"}, false},
		{PullSecretName, []string{"cdi"}, false},
		{"mirror-images", []string{"cdi", "default", "launchlayer", "longhorn-system"}, true},
		{"mirror-images", []string{"bad/name"}, false},
		{"mirror-images", []string{"UPPERCASE"}, false},
		{"mirror-images", []string{"bad.name"}, false},
	} {
		req := TenantControlPlaneRequest{Images: imagetypes.TenantImages{PullSecretName: test.secret, PullSecretNamespaces: test.namespaces}}
		_, err := tenantControlPlaneManifest(req)
		if (err == nil) != test.valid {
			t.Fatalf("secret=%q namespaces=%v: unexpected validation result %v", test.secret, test.namespaces, err)
		}
	}
}

func TestTenantSecretNamespaceBootstrapBehavior(t *testing.T) {
	command := exec.Command("python3", "test_tenant_secret_namespaces.py", "-v")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("tenant namespace bootstrap: %v\n%s", err, output)
	}
}
