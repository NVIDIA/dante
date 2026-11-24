// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"fmt"
	"net/netip"
	"path"
)

//go:embed git_server.sh
var gitServerScript string

// GitServerUnit is the systemd unit that serves the site repository.
const GitServerUnit = "dante-ncpdk-git.service"

// GitServer serves the folder that holds the site repository read-only with
// git daemon, so the cluster's Argo CD reads git://<address>:<port>/<repo>.
type GitServer struct {
	// Address is an IPv4 address on the target host that the cluster reaches.
	Address string
	Port    int
	// BaseDir is the exported folder; the repository is a folder in it.
	BaseDir string
}

// URL is where the server serves a repository folder of BaseDir.
func (g GitServer) URL(repoDir string) string {
	url := "git://" + g.Address
	if g.Port != 9418 {
		url += fmt.Sprintf(":%d", g.Port)
	}
	return url + "/" + path.Base(repoDir)
}

// ValidateGitServer checks the server settings against the repository it serves.
func ValidateGitServer(g GitServer, repoDir string) error {
	if a, err := netip.ParseAddr(g.Address); err != nil || !a.Is4() {
		return fmt.Errorf("git_server.address %q must be an IPv4 address on the target host", g.Address)
	}
	if g.Port < 1 || g.Port > 65535 {
		return fmt.Errorf("git_server.port %d is out of range", g.Port)
	}
	if err := validateDir("git_server.base_dir", g.BaseDir); err != nil {
		return err
	}
	if path.Dir(repoDir) != g.BaseDir {
		return fmt.Errorf("the site repository %s must be a folder directly in git_server.base_dir %s", repoDir, g.BaseDir)
	}
	return nil
}

// ServeSiteRepo installs and starts the git daemon unit, or updates and
// restarts it when its settings changed. A rerun with the same settings
// leaves the running server alone. In dry-run it reports the planned URL.
func (c Client) ServeSiteRepo(ctx context.Context, g GitServer, repoDir string) (string, error) {
	if err := ValidateGitServer(g, repoDir); err != nil {
		return "", err
	}
	url := g.URL(repoDir)
	if c.DryRun {
		return url, nil
	}
	if c.remote == nil {
		return url, fmt.Errorf("NCPDK client is not connected")
	}
	if _, err := c.remote.Run(ctx, gitServerScript, map[string]string{
		"GIT_ADDRESS": g.Address, "GIT_PORT": fmt.Sprint(g.Port), "GIT_BASE_DIR": g.BaseDir,
		"GIT_REPO": path.Base(repoDir), "GIT_UNIT": GitServerUnit,
	}); err != nil {
		return url, fmt.Errorf("serve the site repository: %w", err)
	}
	return url, nil
}
