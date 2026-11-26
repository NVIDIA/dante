// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_ncpdk

import (
	"context"
	"fmt"
	"os"
	"path"

	"github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk"
	nvke_types "github.com/nvidia/dante/src/dante/pkg/dsx/nvke/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_ncpdk/types"
)

// DefaultCAFile is kubeadm's cluster CA, used when neither ca_file nor
// provision-nvke-csc supplies one.
const DefaultCAFile = "/etc/kubernetes/pki/ca.crt"

const (
	TaskName    = "deploy-ncpdk"
	Description = "Enrolls the cluster identity or runs deployctl validate, preview, apply, check or delete for NCPDK's common-services blueprint"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	conf := c.Tasks.DeployNcpdk
	if conf.Skip == nil || !*conf.Skip {
		if err := validateConfig(conf); err != nil {
			return nil, err
		}
	}
	return Task{conf: conf, workflowConf: c}, nil
}

// validateConfig rejects setting combinations before any host work.
func validateConfig(c types.Config) error {
	if c.Inventory.Generate != nil && *c.Inventory.Generate {
		if c.DSXEnv == "" {
			return fmt.Errorf("deploy-ncpdk: inventory.generate needs dsx_env, the inventory environment folder")
		}
		if c.VaultPasswordFile == "" {
			return fmt.Errorf("deploy-ncpdk: inventory.generate needs vault_password_file; it is created when absent")
		}
	}
	for _, r := range c.ArgocdRepositories {
		if r.Name == "" || r.URL == "" {
			return fmt.Errorf("deploy-ncpdk: each argocd_repositories entry needs name and url")
		}
		if r.Password != "" && r.PasswordEnv != "" {
			return fmt.Errorf("deploy-ncpdk: Argo CD repository %s: set password or password_env, not both", r.Name)
		}
		if (r.Password != "" || r.PasswordEnv != "") && r.Username == "" {
			return fmt.Errorf("deploy-ncpdk: Argo CD repository %s: a password needs username", r.Name)
		}
	}
	for _, m := range c.PrerequisiteManifests {
		if m.Path == "" {
			return fmt.Errorf("deploy-ncpdk: each prerequisite_manifests entry needs path")
		}
	}
	if c.CRDTimeoutSeconds < 1 || c.CRDTimeoutSeconds > 14400 {
		return fmt.Errorf("deploy-ncpdk: crd_timeout_seconds must be between 1 and 14400")
	}
	return nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("deploy-ncpdk skipped")
		return results, nil
	}
	// A teardown that runs again after the CSC is gone: provision-nvke-csc's report says the cluster is absent.
	if csc := results.ProvisionNvkeCsc; t.conf.Action == ncpdk.ActionDelete && t.conf.Connectivity.KubeconfigPath == "" &&
		csc != nil && csc.State == nvke_types.StateAbsent {
		log.Notice("deploy-ncpdk delete: provision-nvke-csc reports the cluster absent; nothing to delete", "site", t.conf.Site, "selector", t.conf.Selector)
		results.DeployNcpdk = &types.Result{Action: t.conf.Action, Site: t.conf.Site, Selector: t.conf.Selector, Validation: "cluster-absent"}
		return results, nil
	}
	req, err := t.request(results)
	if err != nil {
		return results, err
	}
	if err := ncpdk.ValidateDeploy(req); err != nil {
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
	result, err := ncpdk.NewClient(connection.Client).Deploy(context.Background(), req)
	results.DeployNcpdk = &result
	return results, err
}

// request takes the installed tool paths from install-ncpdk-tools' result
// unless they are configured.
func (t Task) request(results tasks.WorkflowResults) (ncpdk.DeployRequest, error) {
	c := t.conf
	installed := results.InstallNcpdkTools
	collections, deployctl := c.CollectionsDir, c.Deployctl
	if installed != nil {
		if collections == "" {
			collections = installed.CollectionsDir
		}
		if deployctl == "" {
			deployctl = installed.DeployctlPath
		}
	}
	if collections == "" || deployctl == "" {
		return ncpdk.DeployRequest{}, fmt.Errorf("deploy-ncpdk needs install-ncpdk-tools' result, or collections_dir and deployctl")
	}
	// A cluster that provision-nvke-csc created supplies the kubeconfig and the CA unless they are configured.
	kubeconfig, caFile := c.Connectivity.KubeconfigPath, c.CAFile
	if csc := results.ProvisionNvkeCsc; csc != nil {
		if kubeconfig == "" {
			kubeconfig = csc.KubeconfigPath
		}
		if caFile == "" {
			caFile = csc.CAPath
		}
	}
	if caFile == "" {
		caFile = DefaultCAFile
	}
	inventory := c.InventoryRoot
	if inventory == "" {
		inventory = path.Join(c.SiteConfigDir, "inventory")
	}
	req := ncpdk.DeployRequest{
		Action: c.Action, CollectionsDir: collections, Deployctl: deployctl,
		CollectionSource: path.Join(collections, "nvidia", "dsx"),
		Blueprint:        path.Join(collections, "deployctl", "cluster-bootstrap", "blueprint-oss-common-service.yaml"),
		SpecPath:         ncpdk.DefaultSpecPath(c.SiteConfigDir, c.Site), InventoryRoot: inventory,
		VaultPasswordFile: c.VaultPasswordFile, Site: c.Site, DSXEnv: c.DSXEnv, ArgocdURL: c.ArgocdURL, CarbideURL: c.CarbideURL,
		Connectivity: ncpdk.Connectivity{
			Mode: c.Connectivity.Mode, KubeconfigPath: kubeconfig, IdentityPath: c.Connectivity.IdentityPath,
			TargetKubeconfigContext: c.Connectivity.TargetKubeconfigContext, SSHJumpHost: c.Connectivity.SSHJumpHost,
			KubeApiserverLocalPort: c.Connectivity.KubeApiserverLocalPort,
		},
		Components: c.Components, Selector: c.Selector, ForceBulk: c.ForceBulk != nil && *c.ForceBulk,
		SummaryFile: path.Join(c.SiteConfigDir, "summaries", c.Site+"-"+c.Action+".json"),
		CAFile:      caFile, ConfirmSite: c.ConfirmSite, CRDTimeoutSeconds: c.CRDTimeoutSeconds,
	}
	if c.Inventory.Generate != nil && *c.Inventory.Generate {
		req.Inventory = &ncpdk.Inventory{Values: c.Inventory.Values, NGCAPIKey: t.workflowConf.NGC.APIKey}
	}
	for _, r := range c.ArgocdRepositories {
		repo := ncpdk.ArgocdRepository{Name: r.Name, SecretName: r.SecretName, URL: r.URL, Type: r.Type,
			EnableOCI: r.EnableOCI != nil && *r.EnableOCI, Username: r.Username, Password: r.Password}
		if repo.SecretName == "" {
			repo.SecretName = "dante-repo-" + r.Name
		}
		if repo.Type == "" {
			repo.Type = "helm"
		}
		if r.PasswordEnv != "" {
			if repo.Password != "" {
				return req, fmt.Errorf("argocd_repositories %s: set password or password_env, not both", r.Name)
			}
			repo.Password = os.Getenv(r.PasswordEnv)
			if repo.Password == "" {
				return req, fmt.Errorf("argocd_repositories %s: environment variable %s is empty", r.Name, r.PasswordEnv)
			}
		}
		req.ArgocdRepositories = append(req.ArgocdRepositories, repo)
	}
	var files []ncpdk.ManifestFile
	for _, m := range c.PrerequisiteManifests {
		files = append(files, ncpdk.ManifestFile{Path: m.Path, Name: m.Name, AfterCRD: m.AfterCRD})
	}
	manifests, err := ncpdk.ReadManifests(t.workflowConf.Global.WorkspaceDir, files)
	if err != nil {
		return req, err
	}
	req.PrerequisiteManifests = manifests
	// The secret store's CA Secret that render-ncpdk-site's clients name.
	if render := results.RenderNcpdkSite; render != nil && render.SecretStoreCA != nil && (c.Action == ncpdk.ActionPrepare || c.Action == ncpdk.ActionApply) {
		req.PrerequisiteManifests = append(req.PrerequisiteManifests, ncpdk.SecretStoreCAManifest(c.Site, *render.SecretStoreCA))
	}
	return req, nil
}
