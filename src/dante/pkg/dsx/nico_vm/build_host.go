// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"bytes"
	"fmt"
	"os"
	"runtime"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	dantessh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

func (c Client) requireARM64BuildHost() error {
	if c.local {
		if runtime.GOOS != "linux" || runtime.GOARCH != "arm64" {
			return fmt.Errorf("native DPF image build requires a Linux ARM64 runner")
		}
		return nil
	}
	_, err := c.run(`test "$(uname -s)" = Linux && { test "$(uname -m)" = aarch64 || test "$(uname -m)" = arm64; }`)
	if err != nil {
		return fmt.Errorf("native DPF image build requires a Linux ARM64 SSH target: %w", err)
	}
	return nil
}

func (c Client) authenticateBuildRegistry(config cachetypes.Config) error {
	if c.local {
		return imagecache.AuthenticateLocal(config)
	}
	return imagecache.AuthenticateRemote(config, func(script string, env map[string]string) error {
		_, err := c.runWithEnv(script, env)
		return err
	})
}

func (c Client) stageBuildArchive(target string, archive []byte) error {
	if !c.local {
		_, err := dantessh.RunCommandStreamingInput(c.sshClient, StageArchiveCommand(target), archive)
		return err
	}
	command := danteexec.Command("bash", "-c", StageArchiveCommand(target))
	command.Stdin = bytes.NewReader(archive)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}
