// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package render_ncpdk_site

import (
	"os"
	"path/filepath"
	"testing"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/tasks"
	types "github.com/nvidia/dante/src/dante/tasks/dsx/render_ncpdk_site/types"
)

func TestSiteFilesComeFromTheWorkspaceAndSingleFilesWin(t *testing.T) {
	dir := t.TempDir()
	for p, content := range map[string]string{
		"site-files/carbide-api/site.toml": "from dir\n",
		"site-files/carbide-dhcp/kea.json": "{}\n",
		"override.toml":                    "from file\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	conf := config(t)
	conf.SiteFilesDir = "site-files"
	conf.SiteFiles = []types.SiteFileConfig{{Path: "carbide-api/site.toml", Source: "override.toml"}}
	task := Task{conf: conf}
	task.workflowConf.Global.WorkspaceDir = dir
	files, err := task.siteFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "carbide-api/site.toml" || files[0].Content != "from file\n" || files[1].Path != "carbide-dhcp/kea.json" {
		t.Fatalf("files = %+v", files)
	}
	task.conf.SiteFiles[0].Source = "missing.toml"
	if _, err := task.siteFiles(); err == nil {
		t.Fatal("a missing site file was accepted")
	}
}

func TestGitServerDefaultsToTheIdentityAddressAndTheRepositoryFolder(t *testing.T) {
	on := true
	conf := config(t)
	conf.DSXRepo = "git://192.0.2.10/site"
	conf.GitServer.Enabled = &on
	server, serve := Task{conf: conf}.gitServer(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if !serve || server.Address != "192.0.2.10" || server.Port != 9418 || server.BaseDir != "/var/lib/dante/ncpdk" {
		t.Fatalf("server = %+v", server)
	}
	conf.GitServer.Address, conf.GitServer.BaseDir = "192.0.2.20", "/srv/git"
	server, _ = Task{conf: conf}.gitServer(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if server.Address != "192.0.2.20" || server.BaseDir != "/srv/git" {
		t.Fatalf("configured values were replaced: %+v", server)
	}
	if _, serve := (Task{conf: config(t)}).gitServer(tasks.WorkflowResults{}); serve {
		t.Fatal("git_server is on by default")
	}
}

func TestInitTaskRejectsGitServerWithoutAGitURLAndIncompleteSiteFiles(t *testing.T) {
	on := true
	workflow := tasks.WorkflowConfig{}
	workflow.Tasks.RenderNcpdkSite = config(t)
	workflow.Tasks.RenderNcpdkSite.GitServer.Enabled = &on
	if _, err := InitTask(workflow); err == nil {
		t.Fatal("git_server with an https dsx_repo was accepted")
	}
	workflow.Tasks.RenderNcpdkSite = config(t)
	workflow.Tasks.RenderNcpdkSite.SiteFiles = []types.SiteFileConfig{{Path: "a"}}
	if _, err := InitTask(workflow); err == nil {
		t.Fatal("a site file without a source was accepted")
	}
}

func TestDryRunPlansTheGitServer(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	t.Cleanup(func() { dante_exec.DefaultExecMode = previous })
	on := true
	conf := config(t)
	conf.DSXRepo = "git://192.0.2.10/site"
	conf.GitServer.Enabled = &on
	result, err := Task{conf: conf}.Run(tasks.WorkflowResults{DeployLocalIdentity: identity()})
	if err != nil || result.RenderNcpdkSite.GitURL != "git://192.0.2.10/site" || result.RenderNcpdkSite.GitServer != "dante-ncpdk-git.service" {
		t.Fatalf("result = %+v, err = %v", result.RenderNcpdkSite, err)
	}
}
