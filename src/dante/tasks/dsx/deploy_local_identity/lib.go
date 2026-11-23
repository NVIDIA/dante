// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_local_identity

import (
	"context"
	"fmt"
	"os"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
	"github.com/nvidia/dante/src/dante/pkg/dsx/site_secrets"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_local_identity/types"
)

const (
	TaskName    = "deploy-local-identity"
	Description = "Runs a lab OpenBao and Keycloak on the target host and seeds them for a DSX OS site"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

// InitTask checks the settings before any task of the workflow runs.
func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	t := Task{conf: c.Tasks.DeployLocalIdentity, workflowConf: c}
	if t.conf.Skip != nil && *t.conf.Skip {
		return t, nil
	}
	req, err := t.request()
	if err != nil {
		return t, err
	}
	if _, err := t.seedOverrides(); err != nil {
		return t, err
	}
	return t, local_identity.ValidateRequest(req)
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-local-identity skipped")
		return results, nil
	}
	req, err := t.request()
	if err != nil {
		return results, err
	}
	overrides, err := t.seedOverrides()
	if err != nil {
		return results, err
	}
	if err := local_identity.ValidateRequest(req); err != nil {
		return results, err
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the local identity host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	if t.conf.SeedCluster != "" {
		// helm template needs no cluster: the host's helm and no kubeconfig.
		renders := site_secrets.NewClient(connection.Client, kube.NewRemote(connection.Client, "", false))
		if req.Plan, err = renders.SeedPlan(context.Background(), t.render(), overrides); err != nil {
			return results, fmt.Errorf("generate the seed plan from the render: %w", err)
		}
	}
	result, err := local_identity.NewClient(connection.Client).Deploy(context.Background(), req)
	results.DeployLocalIdentity = &result
	return results, err
}

func (t Task) request() (local_identity.Request, error) {
	req := local_identity.Request{
		Address: t.conf.Address, DataDir: t.conf.DataDir,
		OpenBaoImage: t.conf.OpenBaoImage, KeycloakImage: t.conf.KeycloakImage,
		Namespace: t.conf.Namespace, Realm: t.conf.Realm, Audience: t.conf.Audience,
		ClientScopes: t.conf.ClientScopes, Clients: t.conf.Clients,
		TransitKeys: t.conf.TransitKeys, Policies: t.conf.Policies,
		NGCAPIKey:          t.workflowConf.NGC.APIKey,
		Overwrite:          t.conf.Overwrite != nil && *t.conf.Overwrite,
		HTTPIssuer:         t.conf.HTTPIssuer != nil && *t.conf.HTTPIssuer,
		WaitTimeoutSeconds: t.conf.WaitTimeoutSeconds,
		PKIMounts:          t.conf.PKIMounts, Certificates: t.conf.Certificates,
	}
	// The workflow loader allocates every settings block, so cluster trust is
	// on only when it names a kubeconfig.
	if t.conf.ClusterTrust.KubeconfigPath != "" {
		trust := t.conf.ClusterTrust
		req.ClusterTrust = &trust
	} else if trust := t.conf.ClusterTrust; len(trust.Roles) > 0 || trust.ClusterName != "" || trust.Mount != "" || len(trust.Policies) > 0 ||
		len(trust.Audiences) > 0 || trust.TTL != "" || len(trust.RoleBindings) > 0 {
		return req, fmt.Errorf("cluster_trust needs kubeconfig_path")
	}
	if t.conf.SeedCluster != "" && t.conf.SeedPlanPath != "" {
		return req, fmt.Errorf("set seed_plan_path or seed_cluster, not both")
	}
	if t.conf.SeedOverridesPath != "" && t.conf.SeedCluster == "" {
		return req, fmt.Errorf("seed_overrides_path needs seed_cluster")
	}
	if t.conf.SeedCluster != "" {
		if err := t.render().Validate(); err != nil {
			return req, fmt.Errorf("seed_cluster: %w", err)
		}
	}
	if t.conf.SeedPlanPath != "" {
		data, err := os.ReadFile(t.conf.SeedPlanPath)
		if err != nil {
			return req, fmt.Errorf("read seed plan: %w", err)
		}
		plan, err := local_identity.ParseSeedPlan(data)
		if err != nil {
			return req, err
		}
		req.Plan = plan
	}
	return req, nil
}

func (t Task) render() site_secrets.Render {
	return site_secrets.Render{SiteRepoDir: t.conf.SiteRepoDir, RepoPath: t.conf.RepoPath, Cluster: t.conf.SeedCluster}
}

// seedOverrides returns the built-in seed overrides followed by the
// configured file's, which win a tie.
func (t Task) seedOverrides() (local_identity.SeedPlan, error) {
	overrides, err := site_secrets.ParseSeedOverrides(site_secrets.DefaultSeedOverrides)
	if err != nil || t.conf.SeedOverridesPath == "" {
		return overrides, err
	}
	data, err := os.ReadFile(t.conf.SeedOverridesPath)
	if err != nil {
		return overrides, fmt.Errorf("read seed overrides: %w", err)
	}
	extra, err := site_secrets.ParseSeedOverrides(data)
	if err != nil {
		return overrides, err
	}
	overrides.Secrets = append(overrides.Secrets, extra.Secrets...)
	return overrides, nil
}
