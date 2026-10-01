// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package seed_launch_layer_dh_credentials

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/eventbus"
	"github.com/nvidia/dante/src/dante/pkg/dsx/launchlayer"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico/connection"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/launch-layer/seed_launch_layer_dh_credentials/types"
)

const (
	TaskName    = "seed-launch-layer-dh-credentials"
	Description = "Applies the Calico/nico-rest-api infra fixes and seeds the NGC creds, NICo serviceAuth, NATS serviceAuth, and SSH keypair the launchlayer-dh services need"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	return &Task{conf: c.Tasks.SeedLaunchLayerDhCredentials, workflowConf: c}, nil
}

func (t Task) GetName() string { return TaskName }

func (t Task) Run(r tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice(TaskName + " skipped")
		return r, nil
	}
	apiKey := t.conf.NGCLaunchlayerAPIKey
	if apiKey == "" && (t.conf.LocalImages == nil || !*t.conf.LocalImages) {
		return r, fmt.Errorf("%s requires ngc_launchlayer_api_key (set NGC_LAUNCHLAYER_API_KEY)", TaskName)
	}
	keycloakSecretsDir := t.conf.KeycloakSecretsDir
	if keycloakSecretsDir == "" && r.ConfigureEventBusKeycloakRealm != nil {
		keycloakSecretsDir = r.ConfigureEventBusKeycloakRealm.SecretsDir
	}
	// deploy-launch-layer is normally run standalone, after deploy-dsx-exchange
	// already completed in a PRIOR invocation -- r.ConfigureEventBusKeycloakRealm
	// is nil in that case (fresh WorkflowResults each run), so the fallback
	// above never fires. Fall back to the real, known-on-disk default that
	// task actually wrote to on this host. Found live: without this, the
	// script silently resolved SECRET_FILE to a bare "/launchlayer.secret"
	// (empty dir + filename) and failed with "Missing /launchlayer.secret".
	if keycloakSecretsDir == "" {
		keycloakSecretsDir = eventbus.DefaultKeycloakSecretsDir
	}

	sshClient, closeSSH, err := connection.Connect(t.workflowConf.SSH, t.workflowConf.Global.WorkspaceDir, TaskName)
	if err != nil {
		return r, err
	}
	defer closeSSH()
	client := nico.NewRemoteClient(sshClient, t.workflowConf.GetKubeConfig(r)).WithChartRegistry(t.conf.ChartRegistry.WithDefaults(t.workflowConf.ChartRegistryDefaults()))
	if err := launchlayer.SeedLaunchLayerDHCredentials(client, apiKey, keycloakSecretsDir, t.conf.SSHSecretsDir, t.conf.NicoSourcePath); err != nil {
		return r, err
	}
	r.SeedLaunchLayerDhCredentials = &types.Result{Done: true}
	return r, nil
}
