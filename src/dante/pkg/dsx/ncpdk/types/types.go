// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types holds the NCPDK values that workflow configuration and
// results share, without the client's dependencies.
package types

// HostTool is a command install-ncpdk-tools downloads, verifies and links
// into /usr/local/bin when the host lacks it.
type HostTool struct {
	Name    string `json:"name" yaml:"name" helptext:"Command name, linked as /usr/local/bin/<name>"`
	URL     string `json:"url" yaml:"url" helptext:"https:// download URL"`
	SHA256  string `json:"sha256" yaml:"sha256" helptext:"SHA-256 of the download"`
	Archive string `json:"archive" yaml:"archive" helptext:"Empty for a plain binary; tar for one member of a tar archive; tree to unpack the whole archive (for a toolchain such as Go)"`
	Member  string `json:"member" yaml:"member" helptext:"With tar or tree: the binary's path inside the archive, such as linux-arm64/helm or go/bin/go"`
}

// InstallResult describes the NCPDK tool installation on the target host.
type InstallResult struct {
	NCPDKDir           string `json:"ncpdk_dir" yaml:"ncpdk_dir"`
	NCPDKCommit        string `json:"ncpdk_commit" yaml:"ncpdk_commit"`
	CollectionsDir     string `json:"collections_dir" yaml:"collections_dir"`
	CollectionSource   string `json:"collection_source" yaml:"collection_source"`
	Blueprint          string `json:"blueprint" yaml:"blueprint"`
	CollectionsRelease string `json:"collections_release" yaml:"collections_release"`
	CollectionsCommit  string `json:"collections_commit" yaml:"collections_commit"`
	// ReleaseCheck says how the release was verified: changelog, or commit
	// when the import carries no CHANGELOG and the commit pin is the evidence.
	ReleaseCheck       string `json:"release_check,omitempty" yaml:"release_check,omitempty"`
	DeployctlPath      string `json:"deployctl_path" yaml:"deployctl_path"`
	DeployctlVersion   string `json:"deployctl_version" yaml:"deployctl_version"`
	AnsibleCoreVersion string `json:"ansible_core_version,omitempty" yaml:"ansible_core_version,omitempty"`
	PythonVersion      string `json:"python_version,omitempty" yaml:"python_version,omitempty"`
	// HostTools says, per configured tool, linked (installed by this task),
	// kept (already installed by this task) or present (the host's own).
	HostTools map[string]string `json:"host_tools,omitempty" yaml:"host_tools,omitempty"`
	// MaterializerImage is the local tag of the materializer image built from
	// the checkout (or pulled from the registry), and MaterializerArchive the
	// image archive on the target that render-ncpdk-site loads.
	MaterializerImage   string `json:"materializer_image,omitempty" yaml:"materializer_image,omitempty"`
	MaterializerArchive string `json:"materializer_archive,omitempty" yaml:"materializer_archive,omitempty"`
	Validation          string `json:"validation" yaml:"validation"`
}

// RenderResult describes one materializer render in the site repository.
type RenderResult struct {
	SiteRepoDir string `json:"site_repo_dir" yaml:"site_repo_dir"`
	SpecPath    string `json:"spec_path" yaml:"spec_path"`
	OutputDir   string `json:"output_dir" yaml:"output_dir"`
	Commit      string `json:"commit,omitempty" yaml:"commit,omitempty"`
	Changed     bool   `json:"changed" yaml:"changed"`
	Apps        int    `json:"apps" yaml:"apps"`
	Warnings    int    `json:"warnings" yaml:"warnings"`
	// SiteFiles counts the files written under clusters/<cluster>/files.
	SiteFiles int `json:"site_files,omitempty" yaml:"site_files,omitempty"`
	// GitServer is the systemd unit that serves the site repository, when
	// git_server is enabled, and GitURL the URL it serves it at.
	GitServer string `json:"git_server,omitempty" yaml:"git_server,omitempty"`
	GitURL    string `json:"git_url,omitempty" yaml:"git_url,omitempty"`
	// Preflight is the pull check of the render's images and charts.
	Preflight *PreflightResult `json:"preflight,omitempty" yaml:"preflight,omitempty"`
	// SecretStoreCA is the CA Secret that the render's secret store clients name.
	SecretStoreCA *SecretStoreCA `json:"secret_store_ca,omitempty" yaml:"secret_store_ca,omitempty"`
	Validation    string         `json:"validation" yaml:"validation"`
}

// SecretStoreCA is a Secret, with the secret store's CA (PEM) as ca.crt,
// that deploy-ncpdk writes in each namespace listed.
type SecretStoreCA struct {
	Secret     string   `json:"secret" yaml:"secret"`
	Namespaces []string `json:"namespaces" yaml:"namespaces"`
	PEM        string   `json:"pem" yaml:"pem"`
}

// DeployResult describes one deployctl run or identity enrollment.
type DeployResult struct {
	Action       string `json:"action" yaml:"action"`
	Site         string `json:"site" yaml:"site"`
	SpecPath     string `json:"spec_path" yaml:"spec_path"`
	Selector     string `json:"selector,omitempty" yaml:"selector,omitempty"`
	SummaryFile  string `json:"summary_file,omitempty" yaml:"summary_file,omitempty"`
	IdentityPath string `json:"identity_path,omitempty" yaml:"identity_path,omitempty"`
	CASHA256     string `json:"ca_sha256,omitempty" yaml:"ca_sha256,omitempty"`
	// Succeeded lists the components deployctl's summary reports as
	// successful; NotValidated lists the others with deployctl's reason,
	// such as "siteHealth: Disabled in Cluster".
	Succeeded    []string `json:"succeeded,omitempty" yaml:"succeeded,omitempty"`
	NotValidated []string `json:"not_validated,omitempty" yaml:"not_validated,omitempty"`
	Validation   string   `json:"validation" yaml:"validation"`
}

// TeardownResult lists what destroy-ncpdk-site removed, or would remove in dry-run.
type TeardownResult struct {
	Removed    []string `json:"removed" yaml:"removed"`
	Validation string   `json:"validation" yaml:"validation"`
}

// ToolsDestroyResult is what destroy-ncpdk-tools removed.
type ToolsDestroyResult struct {
	Dir    string `json:"dir" yaml:"dir"`
	Record string `json:"record" yaml:"record"`
	// State is removed, or absent when dir has no record.
	State      string   `json:"state" yaml:"state"`
	Removed    []string `json:"removed,omitempty" yaml:"removed,omitempty"`
	Validation string   `json:"validation" yaml:"validation"`
}

// PreflightResult is the pull check of a render's images and charts.
type PreflightResult struct {
	Images int `json:"images" yaml:"images"`
	Charts int `json:"charts" yaml:"charts"`
	// Failed lists each image or chart that cannot be pulled.
	Failed     []string `json:"failed,omitempty" yaml:"failed,omitempty"`
	Validation string   `json:"validation" yaml:"validation"`
}
