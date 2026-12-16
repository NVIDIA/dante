// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

type Config struct {
	Enabled            *bool             `yaml:"enabled" default:"false" helptext:"Serve the developer workshop through the shared HTTP host"`
	AllowContainerExec *bool             `yaml:"allow_container_exec,omitempty" default:"false" helptext:"Allow local workshop users to open root shells in this deployment's resolved Incus containers"`
	InventoryFile      string            `yaml:"inventory_file" path:"true" helptext:"Optional prepared Expected inventory manifest; only public fixture identities are exposed to lesson examples"`
	SiteName           string            `yaml:"site_name" helptext:"Exact NICo site name used to scope live workshop requests; empty selects a single unambiguous site"`
	ExecutionMode      string            `yaml:"execution_mode" default:"live" helptext:"Workshop requests use live same-origin DANTE proxies; legacy simulation values are ignored"`
	AgentWorkspace     string            `yaml:"agent_workspace" helptext:"Optional absolute workshop path on the browser user's workstation; never the runner container path"`
	Installation       map[string]string `yaml:"installation" helptext:"Non-secret workshop command defaults: source, ref, target, user, workspace, name, key, nicoSource, nicoCommit, stratumCommit, rmsCommit, dataset, port"`
}
