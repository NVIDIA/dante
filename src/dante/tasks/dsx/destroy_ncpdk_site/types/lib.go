// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ncpdk_site

import (
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	deploy_ncpdk "github.com/nvidia/dante/src/dante/tasks/dsx/deploy_ncpdk/types"
)

// Config removes what render-ncpdk-site and deploy-ncpdk added around
// deployctl. deployctl's components are removed first with deploy-ncpdk's
// delete action.
type Config struct {
	Skip                  *bool                         `yaml:"skip" default:"false" helptext:"Skip the teardown"`
	Site                  string                        `yaml:"site" helptext:"Site name, as in deploy-ncpdk; selects the site's Argo CD repository secrets"`
	SiteConfigDir         string                        `yaml:"site_config_dir" default:"/var/lib/dante/ncpdk/site-config" helptext:"Site configuration directory that purge removes"`
	SiteRepoDir           string                        `yaml:"site_repo_dir" default:"/var/lib/dante/ncpdk/site" helptext:"Site Git repository that purge removes"`
	ClusterObjects        *bool                         `yaml:"cluster_objects" default:"true" helptext:"Remove the Argo CD repository secrets and prerequisite manifests from the cluster; false when the cluster is already gone"`
	KubeconfigPath        string                        `yaml:"kubeconfig_path" helptext:"Absolute kubeconfig path on the target; defaults to provision-nvke-csc's kubeconfig"`
	PrerequisiteManifests []deploy_ncpdk.ManifestConfig `yaml:"prerequisite_manifests" helptext:"The manifests deploy-ncpdk applied; their objects are deleted"`
	Purge                 *bool                         `yaml:"purge" default:"false" helptext:"Also remove site_config_dir (inventory, vault password, identity documents) and site_repo_dir"`
}

type Result = ncpdk_types.TeardownResult
