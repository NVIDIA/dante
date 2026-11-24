// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package install_ncpdk_tools

import (
	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

// Config installs the NCPDK tools on the workflow's SSH target.
type Config struct {
	Skip                *bool                  `yaml:"skip" default:"false" helptext:"Skip the NCPDK tool installation"`
	Dir                 string                 `yaml:"dir" default:"/var/lib/dante/ncpdk" helptext:"Absolute directory on the target for the NCPDK checkout and the deployctl build; the SSH user must be able to write it"`
	NCPDKRepository     string                 `yaml:"ncpdk_repository" helptext:"NCPDK Git repository URL"`
	NCPDKRef            string                 `yaml:"ncpdk_ref" helptext:"Full NCPDK commit to install from"`
	CollectionsRelease  string                 `yaml:"collections_release" default:"3.1.3" helptext:"DSX Ansible Collection release the NCPDK checkout must import"`
	CollectionsCommit   string                 `yaml:"collections_commit" default:"081d76d16f301799446fde2f384861a23b9ad9df" helptext:"dsx-ansible-collections commit the NCPDK checkout's imports.yaml must record"`
	DeployctlRepository string                 `yaml:"deployctl_repository" helptext:"deployctl Git repository URL"`
	DeployctlVersion    string                 `yaml:"deployctl_version" helptext:"deployctl release tag or commit to build; required because NCPDK does not pin one"`
	PythonVersion       string                 `yaml:"python_version" default:"3.12" helptext:"Python version uv uses for the collection environment"`
	GoProxy             string                 `yaml:"go_proxy" helptext:"Optional Go module proxy URL for the deployctl build"`
	UVIndex             string                 `yaml:"uv_index" helptext:"Optional Python package index URL for the collection environment"`
	HostTools           []ncpdk_types.HostTool `yaml:"host_tools" helptext:"Commands to install when the host lacks them (Go, uv, kubectl, helm), each with name, url, sha256, archive and member; linked into /usr/local/bin"`
	NCPDKGitUser        string                 `yaml:"ncpdk_git_user" default:"oauth2" helptext:"User name sent with ncpdk_git_token"`
	NCPDKGitToken       string                 `yaml:"ncpdk_git_token" envalias:"NCPDK_GIT_TOKEN" secret:"true" helptext:"HTTPS token that can read a private NCPDK repository"`
	DeployctlGitUser    string                 `yaml:"deployctl_git_user" default:"x-access-token" helptext:"User name sent with deployctl_git_token"`
	DeployctlGitToken   string                 `yaml:"deployctl_git_token" envalias:"DEPLOYCTL_GIT_TOKEN" secret:"true" helptext:"HTTPS token that can read a private deployctl repository"`
	BuildMaterializer   *bool                  `yaml:"build_materializer" default:"true" helptext:"Get the SBOM materializer image through the artifact catalog: pulled from registry, or built from the checkout's dsx-sbom Dockerfile as it is; render-ncpdk-site loads it"`
	DeployctlImage      string                 `yaml:"deployctl_image" helptext:"The materializer Dockerfile's DEPLOYCTL_IMAGE build argument, the deployctl image it copies deployctl from; empty keeps the Dockerfile's own pin"`
	Registry            string                 `yaml:"registry" helptext:"OCI repository prefix to pull deployctl and the materializer image from before building them, as deploy-dsx-site's registry; empty builds both on the host"`
	RegistryUser        string                 `yaml:"registry_user" envalias:"DSX_SITE_REGISTRY_USER" helptext:"Registry user name"`
	RegistryToken       string                 `yaml:"registry_token" envalias:"DSX_SITE_REGISTRY_TOKEN" secret:"true" helptext:"Registry token or password"`
	RegistryTLSVerify   *bool                  `yaml:"registry_tls_verify" default:"true" helptext:"Verify the registry's TLS certificate; false for a plain-HTTP local registry"`
	ArtifactPublish     *bool                  `yaml:"artifact_publish" default:"false" helptext:"Push what this run builds to the registry"`
}

type Result = ncpdk_types.InstallResult
