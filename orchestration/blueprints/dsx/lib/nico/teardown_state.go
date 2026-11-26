// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// RESTNamespaceAbsent confirms that the REST layer removed by DestroyREST is
// absent. It never treats a connection, authorization, or partial namespace
// deletion failure as absence. Dry-run retains the normal API cleanup path.
func (c Client) RESTNamespaceAbsent(ctx context.Context, microk8s bool) (bool, error) {
	if !c.remote {
		return false, fmt.Errorf("NICo REST teardown state requires a remote client")
	}
	cluster := kube.NewRemote(c.sshClient, c.kubeconfigPath, danteexec.DefaultExecMode == "dry-run")
	useMicroK8s := microk8s && strings.TrimSpace(c.kubeconfigPath) == ""
	if useMicroK8s {
		cluster = kube.NewMicroK8sRemote(c.sshClient, danteexec.DefaultExecMode == "dry-run")
	}
	// The selected cluster backend owns the absence check even when an explicit
	// kubeconfig selects ordinary kubectl instead of MicroK8s' bundled command.
	return restNamespaceAbsent(ctx, cluster, microk8s)
}

func restNamespaceAbsent(ctx context.Context, cluster *kube.Client, microk8s bool) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if microk8s {
		absent, err := cluster.MicroK8sAbsent(ctx)
		if err != nil || absent {
			return absent, err
		}
	}
	namespace, err := cluster.Get(ctx, "", "namespace", "nico-rest")
	if err != nil {
		return false, fmt.Errorf("verify NICo REST teardown state: %w", err)
	}
	return !cluster.DryRun && namespace == nil, nil
}
