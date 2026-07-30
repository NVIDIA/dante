// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_lab

type Config struct {
	Skip           *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo lab cleanup"`
	Confirm        *bool  `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo lab cleanup"`
	CleanNico      *bool  `yaml:"clean_nico" default:"true" helptext:"Run helm-prereqs/clean.sh before removing the generated worktree"`
	SourcePath     string `yaml:"source_path" path:"true" helptext:"Authoritative unified checkout used to remove the lab worktree and optionally clean NICo"`
	LabSourcePath  string `yaml:"lab_source_path" path:"true" helptext:"Detached lab worktree created by prepare-nico-lab-config"`
	UninstallK3s   *bool  `yaml:"uninstall_k3s" default:"false" helptext:"Run the official K3s uninstall script on this host"`
	K3sRole        string `yaml:"k3s_role" default:"server" helptext:"K3s role on this host: server or agent"`
	RemoveRegistry *bool  `yaml:"remove_registry" default:"false" helptext:"Remove the NICo registry container; its persistent data volume is retained"`
	RegistryName   string `yaml:"registry_name" default:"nico-registry" helptext:"Registry container to remove"`
	UseSudo        *bool  `yaml:"use_sudo" default:"true" helptext:"Use sudo when uninstalling K3s"`
}

type Result struct {
	CleanedNICo      bool `yaml:"cleaned_nico"`
	RemovedLabSource bool `yaml:"removed_lab_source"`
	UninstalledK3s   bool `yaml:"uninstalled_k3s"`
	RemovedRegistry  bool `yaml:"removed_registry"`
}
