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

func (c Client) requireBuildHost(architecture string) error {
	if c.local {
		if runtime.GOOS != "linux" || runtime.GOARCH != architecture {
			return fmt.Errorf("native DPF image build requires a matching Linux %s runner", architecture)
		}
		return nil
	}
	actual, err := c.targetArchitecture()
	if err != nil {
		return err
	}
	if actual != architecture {
		return fmt.Errorf("native DPF image build requires Linux %s, found %s", architecture, actual)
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

// requireARM64BuildHost preserves the ARM-specific check for callers that require it.
func (c Client) requireARM64BuildHost() error { return c.requireBuildHost("arm64") }
