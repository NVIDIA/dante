// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_rest

import (
	"errors"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/pkg/report_visualizer"
	"github.com/nvidia/dante/src/dante/tasks"
	stages "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages"
	types "github.com/nvidia/dante/src/dante/tasks/destroy_nico/stages/releases/destroy_nico_rest/types"
)

const (
	stageName = "destroy-nico-rest"
)

type stage struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// Run executes the destroy-nico-rest stage: Uninstalls the NICo REST and
// Temporal releases and removes their namespaces. It records its result on
// prior.DestroyNicoRest so later stages can consume it, and also returns it.
func Run(w tasks.WorkflowConfig, conf types.Config, prior *stages.Results) (*types.Result, error) {
	err := stage{conf: conf, workflowConf: w}.run(prior)
	return prior.DestroyNicoRest, err
}

func (t stage) run(prior *stages.Results) error {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(stageName + " skipped")
		return nil
	}
	sourcePath := t.conf.SourcePath
	if sourcePath == "" && prior.Deploy.ConfigureNico != nil {
		sourcePath = prior.Deploy.ConfigureNico.SourcePath
	}
	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, stageName)
	if err != nil {
		return err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(prior.Workflow))
	forwardErr := client.StopRESTEndpointForwards()
	kubernetesProxy := report_visualizer.NormalizeNICoKubernetesProxyConfig(t.workflowConf.Global.Visualizer.NICoK8sProxy)
	kubernetesStatusProxy := client.KubernetesStatusProxy(nico.KubernetesStatusProxyRequest{Port: kubernetesProxy.LocalPort})
	kubernetesProxyErr := kubernetesStatusProxy.StopProxy()
	result, destroyErr := client.DestroyREST(nico.DestroyRESTRequest{
		Confirm: t.conf.Confirm != nil && *t.conf.Confirm, SourcePath: sourcePath,
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
	})
	if forwardErr != nil || kubernetesProxyErr != nil || destroyErr != nil {
		return errors.Join(
			wrapDestroyError("stop NICo REST endpoint forwards", forwardErr),
			wrapDestroyError("stop NICo Kubernetes status proxy", kubernetesProxyErr),
			wrapDestroyError("destroy NICo REST platform", destroyErr),
		)
	}
	prior.DestroyNicoRest = &types.Result{Removed: result.Removed, NamespaceRemoved: result.NamespaceRemoved}
	return nil
}

func wrapDestroyError(operation string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", operation, err)
}
