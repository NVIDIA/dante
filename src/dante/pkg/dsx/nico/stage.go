// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	dante_ssh "github.com/nvidia/dante/src/dante/pkg/ssh"
)

// StageFile writes content to path on the target host (over SSH stdin when
// remote, directly when local), creating parent directories, mode 0600.
//
// Use it for payloads too large to travel as script environment: exported
// variables are part of every child process's environment, and the kernel
// rejects a single environment string above MAX_ARG_STRLEN (128 KiB) with
// E2BIG, so a large manifest passed through RunScript's env would make every
// kubectl/helm call in that script fail. Nothing of the content reaches the
// command line or the action log.
func (c Client) StageFile(path string, content []byte) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("nico.StageFile: empty path")
	}
	if c.remote {
		if err := dante_ssh.RequireClient(c.sshClient); err != nil {
			return err
		}
		// $HOME-relative paths are expanded by the remote shell; the path is
		// single-quoted otherwise.
		target := shellQuote(path)
		if strings.HasPrefix(path, "$HOME/") || strings.HasPrefix(path, "${HOME}/") {
			target = `"` + path + `"`
		}
		command := fmt.Sprintf("set -eu; umask 077; mkdir -p \"$(dirname %s)\"; cat > %s", target, target)
		if _, err := dante_ssh.RunCommandStreamingInput(c.sshClient, command, content); err != nil {
			return fmt.Errorf("nico.StageFile %s: %w", path, err)
		}
		return nil
	}
	if strings.HasPrefix(path, "$HOME/") || strings.HasPrefix(path, "${HOME}/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		path = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "$HOME/"), "${HOME}/"))
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, content, 0o600)
}
