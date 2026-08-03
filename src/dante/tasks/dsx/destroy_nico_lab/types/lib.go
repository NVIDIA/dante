// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_lab

type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo lab cleanup"`
	Confirm        *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo lab cleanup"`
	CleanNico      *bool  `yaml:"clean_nico" default:"true" helptext:"Run helm-prereqs/clean.sh before removing the generated worktree"`
	SourcePath     string `yaml:"source_path" path:"true" helptext:"Authoritative unified checkout used to remove the lab worktree and optionally clean NICo"`
	LabSourcePath  string `yaml:"lab_source_path" path:"true" helptext:"Detached lab worktree created by prepare-nico-lab-config"`
	RemoveSource   *bool  `yaml:"remove_source" default:"false" helptext:"Remove the authoritative checkout after removing its generated lab worktree"`
	RemoveImages   *bool  `yaml:"remove_images" default:"false" helptext:"Remove Docker image tags whose repository is under image_repository_prefix"`
	ImagePrefix    string `yaml:"image_repository_prefix" helptext:"Exact NICo Docker repository prefix to remove, for example spark-devtech1:5000/nico"`
	RemoveCache    *bool  `yaml:"remove_build_cache" default:"false" helptext:"Prune unused Docker builder cache matching build_cache_filter"`
	CacheBuilder   string `yaml:"build_cache_builder" default:"dante-nico" helptext:"Dedicated Docker Buildx builder to remove with its NICo-owned cache"`
	CacheFilter    string `yaml:"build_cache_filter" default:"description~=nico|infra-controller" helptext:"Docker builder cache ownership filter used when remove_build_cache is true"`
	SudoPassword   string `yaml:"sudo_password" envalias:"NICO_SUDO_PASSWORD" secret:"true" helptext:"Optional sudo password for exact-path cleanup; defaults to ssh.password"`
	UninstallK3s   *bool  `yaml:"uninstall_k3s" default:"false" helptext:"Run the official K3s uninstall script on this host"`
	K3sRole        string `yaml:"k3s_role" default:"server" helptext:"K3s role on this host: server or agent"`
	RemoveRegistry *bool  `yaml:"remove_registry" default:"false" helptext:"Remove the NICo registry container; its persistent data volume is retained"`
	RegistryName   string `yaml:"registry_name" default:"nico-registry" helptext:"Registry container to remove"`
	UseSudo        *bool  `yaml:"use_sudo" default:"true" helptext:"Use sudo when uninstalling K3s"`
}

type Result struct {
	CleanedNICo      bool `yaml:"cleaned_nico"`
	RemovedLabSource bool `yaml:"removed_lab_source"`
	RemovedSource    bool `yaml:"removed_source"`
	RemovedImages    int  `yaml:"removed_images"`
	PrunedBuildCache bool `yaml:"pruned_build_cache"`
	UninstalledK3s   bool `yaml:"uninstalled_k3s"`
	RemovedRegistry  bool `yaml:"removed_registry"`
}
