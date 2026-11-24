// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

//go:embed teardown.sh
var teardownScript string

type TeardownResult = ncpdk_types.TeardownResult

// TeardownRequest removes what render-ncpdk-site and deploy-ncpdk added
// around deployctl: the git server unit, DANTE's Argo CD repository secrets
// and the prerequisite manifests, and with Purge the site configuration
// (inventory, vault password, identity documents) and the site repository.
// deployctl's own components are removed by deploy-ncpdk's delete action.
type TeardownRequest struct {
	Site          string
	SiteConfigDir string
	SiteRepoDir   string
	// KubeconfigPath reaches the cluster; empty skips the cluster objects
	// (for example when the cluster itself is being destroyed).
	KubeconfigPath        string
	PrerequisiteManifests []Manifest
	Purge                 bool
}

// ValidateTeardown checks a request without connecting to the host.
func ValidateTeardown(req TeardownRequest) error {
	if !siteName.MatchString(req.Site) {
		return fmt.Errorf("site %q is not a site name", req.Site)
	}
	for label, dir := range map[string]string{"site config dir": req.SiteConfigDir, "site repository dir": req.SiteRepoDir} {
		if err := validateDir(label, dir); err != nil {
			return err
		}
		if strings.Count(dir, "/") < 2 {
			return fmt.Errorf("%s %s is too close to the root to remove", label, dir)
		}
	}
	if req.KubeconfigPath != "" {
		if err := validateDir("kubeconfig path", req.KubeconfigPath); err != nil {
			return err
		}
	}
	return validatePrerequisites(DeployRequest{PrerequisiteManifests: req.PrerequisiteManifests, Connectivity: Connectivity{KubeconfigPath: orDefault(req.KubeconfigPath, "/unused")}})
}

func orDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// PlannedTeardown lists what a request removes.
func PlannedTeardown(req TeardownRequest) TeardownResult {
	result := TeardownResult{Removed: []string{"systemd unit " + GitServerUnit}}
	if req.KubeconfigPath != "" {
		result.Removed = append(result.Removed, "DANTE's secrets labeled "+repositoryOwner(req.Site)+" in any namespace")
		for _, m := range req.PrerequisiteManifests {
			result.Removed = append(result.Removed, "prerequisite manifest "+m.Name)
		}
	}
	if req.Purge {
		result.Removed = append(result.Removed, req.SiteConfigDir, req.SiteRepoDir)
	}
	return result
}

// Teardown removes the request's objects; every step tolerates objects that
// are already gone, so a rerun succeeds. In dry-run it lists them only.
func (c Client) Teardown(ctx context.Context, req TeardownRequest) (TeardownResult, error) {
	if err := ValidateTeardown(req); err != nil {
		return TeardownResult{}, err
	}
	planned := PlannedTeardown(req)
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NCPDK client is not connected")
	}
	manifests, err := json.Marshal(req.PrerequisiteManifests)
	if err != nil {
		return planned, err
	}
	if _, err := c.remote.Run(ctx, teardownScript, map[string]string{
		"GIT_UNIT": GitServerUnit, "SITE": req.Site, "KUBECONFIG_PATH": req.KubeconfigPath, "MANIFESTS_JSON": string(manifests),
		"PURGE": fmt.Sprint(req.Purge), "SITE_CONFIG_DIR": path.Clean(req.SiteConfigDir), "SITE_REPO_DIR": path.Clean(req.SiteRepoDir),
	}); err != nil {
		return planned, fmt.Errorf("tear down the NCPDK site: %w", err)
	}
	planned.Validation = "removed"
	return planned, nil
}

// repositoryOwner is the label selector of a site's DANTE repository secrets.
func repositoryOwner(site string) string {
	return "app.kubernetes.io/managed-by=dante,dante.nvidia.com/ncpdk-site=" + site
}
