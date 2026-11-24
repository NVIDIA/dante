// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_site

import (
	"context"
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk"
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/destroy_ncpdk_site/types"
)

const (
	TaskName    = "destroy-ncpdk-site"
	Description = "Removes the NCPDK site's git server, DANTE's Argo CD repository secrets and prerequisite manifests, and with purge the site configuration and repository"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	conf := c.Tasks.DestroyNcpdkSite
	if conf.Skip == nil || !*conf.Skip {
		if conf.Site == "" {
			return nil, fmt.Errorf("destroy-ncpdk-site needs site")
		}
		if conf.ClusterObjects != nil && !*conf.ClusterObjects && len(conf.PrerequisiteManifests) > 0 {
			return nil, fmt.Errorf("destroy-ncpdk-site: prerequisite_manifests are deleted from the cluster; they need cluster_objects: true")
		}
	}
	return Task{conf: conf, workflowConf: c}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("destroy-ncpdk-site skipped")
		return results, nil
	}
	req, err := t.request(results)
	if err != nil {
		return results, err
	}
	if err := ncpdk.ValidateTeardown(req); err != nil {
		return results, err
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the NCPDK host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	result, err := ncpdk.NewClient(connection.Client).Teardown(context.Background(), req)
	results.DestroyNcpdkSite = &result
	return results, err
}

func (t Task) request(results tasks.WorkflowResults) (ncpdk.TeardownRequest, error) {
	c := t.conf
	req := ncpdk.TeardownRequest{Site: c.Site, SiteConfigDir: c.SiteConfigDir, SiteRepoDir: c.SiteRepoDir, Purge: c.Purge != nil && *c.Purge}
	// provision-nvke-csc's report says the cluster is gone (a teardown run again): only the host side is left.
	absent := c.KubeconfigPath == "" && results.ProvisionNvkeCsc != nil && results.ProvisionNvkeCsc.State == nvke_types.StateAbsent
	if absent {
		log.Notice("destroy-ncpdk-site: provision-nvke-csc reports the cluster absent; skipping the cluster objects", "site", c.Site)
	}
	if (c.ClusterObjects == nil || *c.ClusterObjects) && !absent {
		req.KubeconfigPath = c.KubeconfigPath
		if req.KubeconfigPath == "" && results.ProvisionNvkeCsc != nil {
			req.KubeconfigPath = results.ProvisionNvkeCsc.KubeconfigPath
		}
		if req.KubeconfigPath == "" {
			return req, fmt.Errorf("destroy-ncpdk-site needs kubeconfig_path or provision-nvke-csc's result, or cluster_objects: false")
		}
		manifests, err := ncpdk.ReadManifests(t.workflowConf.Global.WorkspaceDir, manifestFiles(c))
		if err != nil {
			return req, err
		}
		req.PrerequisiteManifests = manifests
	}
	return req, nil
}

func manifestFiles(c types.Config) []ncpdk.ManifestFile {
	var out []ncpdk.ManifestFile
	for _, m := range c.PrerequisiteManifests {
		out = append(out, ncpdk.ManifestFile{Path: m.Path, Name: m.Name, AfterCRD: m.AfterCRD})
	}
	return out
}
