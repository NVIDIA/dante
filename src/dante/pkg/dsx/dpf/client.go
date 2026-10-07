// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package dpf

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
	"os"
)

// Client executes DPF operations locally or through an existing SSH connection.
// Both execution paths use the shared explicit dry-run boundary.
type Client struct {
	ssh   dantessh.Client
	local bool
}

func NewClient(ssh dantessh.Client) Client { return Client{ssh: ssh} }
func NewLocalClient() Client               { return Client{local: true} }
func (c Client) run(script string, charts charttypes.Config) error {
	wrapped, env, err := chartcache.WrapScript(script, charts)
	if err != nil {
		return err
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("DPF operation", map[string]any{"script": script, "local": c.local})
	}
	if !c.local {
		if err := dantessh.RequireClient(c.ssh); err != nil {
			return err
		}
		_, err := dantessh.RunScriptStreamingWithEnv(c.ssh, wrapped, env)
		return err
	}
	cmd := danteexec.Command("bash", "-c", wrapped)
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdout, cmd.Stderr = log.StdoutStream(), log.StderrStream()
	return cmd.Run()
}
