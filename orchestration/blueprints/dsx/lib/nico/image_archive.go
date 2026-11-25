// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"os"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// LoadDockerArchive streams a local docker-save archive into the target Docker
// daemon. It never buffers the archive in memory or retains a target tar file.
func (c Client) LoadDockerArchive(path string) error {
	if dante_exec.DefaultExecMode == "dry-run" {
		return dante_exec.RecordActionEvent("dsx load docker archive", map[string]interface{}{"path": path, "remote": c.remote})
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if !c.remote {
		cmd := dante_exec.Command("docker", "load")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = f, os.Stdout, os.Stderr
		return cmd.Run()
	}
	if err := dante_ssh.RequireClient(c.sshClient); err != nil {
		return err
	}
	session, err := c.sshClient.NewSession()
	if err != nil {
		return err
	}
	defer session.Close()
	session.Stdin, session.Stdout, session.Stderr = f, os.Stdout, os.Stderr
	if err := session.Run("docker load"); err != nil {
		return fmt.Errorf("sync Docker archive to target: %w", err)
	}
	return nil
}
