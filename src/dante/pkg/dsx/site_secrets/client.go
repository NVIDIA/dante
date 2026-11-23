// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package site_secrets reads a rendered DSX OS site: the Argo CD Applications
// of a cluster, and the Helm charts and plain manifest folders in the site
// repository that their sources name. It lists the secret-store entries that
// the render's secrets-operator objects read, as a seed plan for
// deploy-local-identity.
package site_secrets

import (
	"context"
	_ "embed"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/kube"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

//go:embed files.sh
var filesScript string

var (
	clusterName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	relativePath = regexp.MustCompile(`^[A-Za-z0-9._-]+(/[A-Za-z0-9._-]+)*$`)
)

// Render names one rendered cluster in a site repository.
type Render struct {
	SiteRepoDir string
	// RepoPath is the folder in the site repository that holds the renders.
	RepoPath string
	Cluster  string
}

// Validate checks a render's location without connecting anywhere.
func (r Render) Validate() error {
	if !path.IsAbs(r.SiteRepoDir) || path.Clean(r.SiteRepoDir) != r.SiteRepoDir || r.SiteRepoDir == "/" || strings.ContainsAny(r.SiteRepoDir, " \t\r\n\x00'\"$`\\") {
		return fmt.Errorf("site repository dir must be a clean absolute path without spaces or shell metacharacters")
	}
	if !relativePath.MatchString(r.RepoPath) || strings.Contains(r.RepoPath, "..") {
		return fmt.Errorf("repository path must be a relative folder")
	}
	if !clusterName.MatchString(r.Cluster) {
		return fmt.Errorf("cluster name %q must be a DNS label", r.Cluster)
	}
	return nil
}

func (r Render) planner(h host, helm helmRunner) planner {
	return planner{host: h, helm: helm, repoDir: r.SiteRepoDir, clusterDir: path.Join(r.SiteRepoDir, r.RepoPath, r.Cluster)}
}

// host reads the rendered site on the target.
type host interface {
	Kind(ctx context.Context, target string) (string, error)
	ReadYAML(ctx context.Context, dir string, recurse bool) ([]byte, error)
}

// helmRunner runs helm template on the target.
type helmRunner interface {
	Helm(ctx context.Context, input []byte, args ...string) ([]byte, error)
}

type sshHost struct{ client dante_ssh.Client }

func (h sshHost) run(mode, target string, recurse bool) ([]byte, error) {
	return dante_ssh.RunScriptCaptureWithEnv(h.client, filesScript, map[string]string{"MODE": mode, "TARGET_DIR": target, "RECURSE": fmt.Sprint(recurse)})
}

func (h sshHost) Kind(_ context.Context, target string) (string, error) {
	output, err := h.run("kind", target, false)
	return strings.TrimSpace(string(output)), err
}

func (h sshHost) ReadYAML(_ context.Context, dir string, recurse bool) ([]byte, error) {
	return h.run("read", dir, recurse)
}

// Client reads renders on the target host. It only reads: helm template
// needs no cluster.
type Client struct {
	DryRun bool
	host   host
	helm   helmRunner
}

// NewClient reads the render over SSH and runs helm template through helm.
func NewClient(sshClient dante_ssh.Client, helm *kube.Client) Client {
	return Client{DryRun: dante_exec.DefaultExecMode == "dry-run", host: sshHost{client: sshClient}, helm: helm}
}

func (c Client) connected() error {
	if c.host == nil || c.helm == nil {
		return fmt.Errorf("site secrets client is not connected")
	}
	return nil
}
