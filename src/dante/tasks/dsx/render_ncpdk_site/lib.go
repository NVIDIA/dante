// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package render_ncpdk_site

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	"github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk"
	"github.com/nvidia/dante/src/dante/pkg/dsx/site_secrets"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/render_ncpdk_site/types"
)

const (
	TaskName    = "render-ncpdk-site"
	Description = "Renders a cluster's Argo CD manifests with the DSX OS SBOM materializer into a site Git repository"
)

type Task struct {
	conf         types.Config
	workflowConf tasks.WorkflowConfig
}

func InitTask(c tasks.WorkflowConfig) (tasks.Task, error) {
	conf := c.Tasks.RenderNcpdkSite
	if conf.Skip == nil || !*conf.Skip {
		for _, f := range conf.SiteFiles {
			if f.Path == "" || f.Source == "" {
				return nil, fmt.Errorf("render-ncpdk-site: each site_files entry needs path and source")
			}
		}
		if g := conf.GitServer; g.Enabled != nil && *g.Enabled && !strings.HasPrefix(conf.DSXRepo, "git://") {
			return nil, fmt.Errorf("render-ncpdk-site: git_server serves git://; set dsx_repo to the git:// URL Argo CD reads")
		}
	}
	return Task{conf: conf, workflowConf: c}, nil
}

func (Task) GetName() string { return TaskName }

func (t Task) Run(results tasks.WorkflowResults) (tasks.WorkflowResults, error) {
	if t.conf.Skip != nil && *t.conf.Skip {
		log.Notice("render-ncpdk-site skipped")
		return results, nil
	}
	req := t.request(results)
	files, err := t.siteFiles()
	if err != nil {
		return results, err
	}
	req.SiteFiles = files
	if err := ncpdk.ValidateRender(req); err != nil {
		return results, err
	}
	server, serve := t.gitServer(results)
	if serve {
		if err := ncpdk.ValidateGitServer(server, req.SiteRepoDir); err != nil {
			return results, err
		}
	}
	connection, err := dante_ssh.ConnectWithFallback(dante_ssh.ConnectWithFallbackRequest{
		Base: t.workflowConf.SSH, WorkspaceDir: t.workflowConf.Global.WorkspaceDir,
	})
	if err != nil {
		return results, fmt.Errorf("connect to the render host: %w", err)
	}
	defer dante_ssh.CloseClient(connection.Client)
	if err := dante_ssh.RequireClient(connection.Client); err != nil {
		return results, err
	}
	client := ncpdk.NewClient(connection.Client)
	// deploy-local-identity's lab CA, when the render uses its secret store.
	if identity := results.DeployLocalIdentity; identity != nil && identity.CAPath != "" && req.VaultAddress == identity.VaultAddress {
		if req.SecretStoreCA, err = client.ReadCA(context.Background(), identity.CAPath); err != nil {
			return results, err
		}
	}
	preflightOn := t.conf.Preflight == nil || *t.conf.Preflight
	// With the preflight, the render is committed only after it passes, so Argo CD never reads a render
	// that cannot be pulled.
	commit := req.Commit
	if preflightOn {
		req.Commit = false
	}
	result, err := client.Render(context.Background(), req)
	results.RenderNcpdkSite = &result
	if err != nil {
		return results, err
	}
	if preflightOn {
		// The site-secrets render reader lists the images and charts; helm template needs no cluster.
		reader := site_secrets.NewClient(connection.Client, kube.NewRemote(connection.Client, "", false))
		inventory, err := reader.Inventory(context.Background(), site_secrets.Render{SiteRepoDir: req.SiteRepoDir, RepoPath: "materialized_files", Cluster: req.ClusterName})
		if err != nil {
			return results, fmt.Errorf("list the render's images and charts: %w", err)
		}
		preflight, err := client.Preflight(context.Background(), inventory, t.workflowConf.NGC.APIKey)
		result.Preflight = &preflight
		if err != nil {
			return results, err
		}
		if commit {
			if err := client.CommitRender(context.Background(), req, &result); err != nil {
				return results, err
			}
		}
	}
	if !serve {
		return results, nil
	}
	gitURL, err := client.ServeSiteRepo(context.Background(), server, req.SiteRepoDir)
	result.GitServer, result.GitURL = ncpdk.GitServerUnit, gitURL
	if err == nil && gitURL != req.DSXRepo && gitURL+".git" != req.DSXRepo {
		log.Notice(fmt.Sprintf("render-ncpdk-site: the git server serves %s but dsx_repo is %s", gitURL, req.DSXRepo))
	}
	return results, err
}

// gitServer returns the git daemon settings when git_server is enabled. The
// address defaults to deploy-local-identity's, where the cluster already
// reaches the site's lab services.
func (t Task) gitServer(results tasks.WorkflowResults) (ncpdk.GitServer, bool) {
	g := t.conf.GitServer
	if g.Enabled == nil || !*g.Enabled {
		return ncpdk.GitServer{}, false
	}
	server := ncpdk.GitServer{Address: g.Address, Port: g.Port, BaseDir: g.BaseDir}
	if server.Address == "" && results.DeployLocalIdentity != nil {
		if u, err := url.Parse(results.DeployLocalIdentity.VaultAddress); err == nil {
			server.Address = u.Hostname()
		}
	}
	if server.BaseDir == "" {
		server.BaseDir = path.Dir(t.conf.SiteRepoDir)
	}
	return server, true
}

// siteFiles reads site_files_dir and site_files from the workspace.
func (t Task) siteFiles() ([]ncpdk.SiteFile, error) {
	local := func(p string) string {
		if filepath.IsAbs(p) || t.workflowConf.Global.WorkspaceDir == "" {
			return p
		}
		return filepath.Join(t.workflowConf.Global.WorkspaceDir, p)
	}
	byPath := map[string]string{}
	if dir := t.conf.SiteFilesDir; dir != "" {
		root := local(dir)
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("site file %s is not a regular file", p)
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			byPath[filepath.ToSlash(rel)] = string(data)
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("read site_files_dir: %w", err)
		}
	}
	for _, f := range t.conf.SiteFiles {
		data, err := os.ReadFile(local(f.Source))
		if err != nil {
			return nil, fmt.Errorf("read site file %s: %w", f.Path, err)
		}
		byPath[f.Path] = string(data)
	}
	var out []ncpdk.SiteFile
	for p, content := range byPath {
		out = append(out, ncpdk.SiteFile{Path: p, Content: content})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// request fills the secret store and issuer from deploy-local-identity's
// result when they are not configured.
func (t Task) request(results tasks.WorkflowResults) ncpdk.RenderRequest {
	c := t.conf
	req := ncpdk.RenderRequest{
		SiteRepoDir: c.SiteRepoDir, ClusterName: c.ClusterName, ClusterRole: c.ClusterRole, MaterializerImage: c.MaterializerImage,
		DSXRepo: c.DSXRepo, DSXRepoPath: c.DSXRepoPath, DSXRepoRef: c.DSXRepoRef,
		HelmRepo: c.HelmRepo, OCIRepo: c.OCIRepo, ImageRepo: c.ImageRepo, VaultAddress: c.VaultAddress,
		OAuth: ncpdk.OAuth{IssuerURL: c.OAuth.IssuerURL, JWKSURL: c.OAuth.JWKSURL, TokenURL: c.OAuth.TokenURL, Audience: c.OAuth.Audience},
		Apps:  c.Apps, Overrides: c.Overrides, Spec: c.Spec, Commit: c.Commit == nil || *c.Commit,
	}
	// Without a configured image, the render uses the materializer image that install-ncpdk-tools built.
	if req.MaterializerImage == "" && results.InstallNcpdkTools != nil {
		req.MaterializerImage, req.MaterializerArchive = results.InstallNcpdkTools.MaterializerImage, results.InstallNcpdkTools.MaterializerArchive
	}
	rootNamespace := c.RootVaultNamespace != nil && *c.RootVaultNamespace
	req.VaultNamespace = c.VaultNamespace
	identity := results.DeployLocalIdentity
	if identity != nil {
		if req.VaultAddress == "" {
			req.VaultAddress = identity.VaultAddress
		}
		if req.VaultNamespace == "" && !rootNamespace {
			req.VaultNamespace = identity.Namespace
		}
		if req.OAuth == (ncpdk.OAuth{}) {
			req.OAuth = ncpdk.OAuth{IssuerURL: identity.IssuerURL, JWKSURL: identity.JWKSURL, TokenURL: identity.TokenURL, Audience: identity.Audience}
		}
	}
	if rootNamespace {
		req.VaultNamespace = ""
	}
	if c.SiteBootstrap.Enabled == nil || *c.SiteBootstrap.Enabled {
		bootstrap := ncpdk.SiteBootstrapKeycloak{URL: c.SiteBootstrap.URL, Realm: c.SiteBootstrap.Realm, ClientID: c.SiteBootstrap.ClientID}
		if identity != nil {
			if bootstrap.URL == "" {
				bootstrap.URL = strings.SplitN(identity.JWKSURL, "/realms/", 2)[0]
			}
			if bootstrap.Realm == "" {
				bootstrap.Realm = identity.Realm
			}
		}
		if bootstrap.ClientID == "" {
			bootstrap.ClientID = "nico-rest-site"
		}
		req.SiteBootstrap = &bootstrap
	}
	return req
}
