// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico_k3s

type Config struct {
	Skip              *bool    `yaml:"skip" default:"false" helptext:"If true, skip K3s installation"`
	Role              string   `yaml:"role" default:"server" helptext:"Install this host as a K3s server or agent"`
	ServerURL         string   `yaml:"server_url" helptext:"K3s server URL required for an agent"`
	TokenFile         string   `yaml:"token_file" path:"true" helptext:"Local token file required for an agent; raw tokens are intentionally not accepted"`
	NodeIP            string   `yaml:"node_ip" helptext:"Node address advertised to the multi-host cluster"`
	Version           string   `yaml:"version" helptext:"Optional pinned K3s version"`
	InstallScriptURL  string   `yaml:"install_script_url" default:"https://get.k3s.io" helptext:"K3s installer URL used when install_script_path is empty"`
	InstallScriptPath string   `yaml:"install_script_path" path:"true" helptext:"Optional pre-downloaded K3s installer"`
	Disable           []string `yaml:"disable" helptext:"K3s packaged components to disable; use servicelb when MetalLB will be deployed"`
	UseSudo           *bool    `yaml:"use_sudo" default:"true" helptext:"Use sudo for K3s installation"`
	KubeconfigOutput  string   `yaml:"kubeconfig_output" path:"true" helptext:"Server-only destination for a copied K3s kubeconfig"`
}

type Result struct {
	Role           string `yaml:"role"`
	ServerURL      string `yaml:"server_url"`
	KubeconfigPath string `yaml:"kubeconfig_path"`
	TokenFile      string `yaml:"token_file"`
}
