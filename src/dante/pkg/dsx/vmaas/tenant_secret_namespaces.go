// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package vmaas

import (
	_ "embed"
	"fmt"
	"regexp"
)

//go:embed assets/tenant-secret-namespaces.py
var tenantSecretNamespacesPython string

func validateTenantSecretNamespaces(req TenantControlPlaneRequest) error {
	if len(req.Images.PullSecretNamespaces) == 0 {
		return nil
	}
	if req.Images.PullSecretName == "" || req.Images.PullSecretName == PullSecretName {
		return fmt.Errorf("pull_secret_namespaces requires a mirror pull_secret_name distinct from the private VMaaS secret")
	}
	for _, namespace := range req.Images.PullSecretNamespaces {
		if len(namespace) > 63 || !regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`).MatchString(namespace) {
			return fmt.Errorf("invalid tenant pull secret namespace %q", namespace)
		}
	}
	return nil
}
