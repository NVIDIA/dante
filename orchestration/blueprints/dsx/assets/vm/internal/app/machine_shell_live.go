// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package app

import (
	"context"
	"io"
	"os"
	"path/filepath"

	toolssh "github.com/nvidia/dante/src/vm/internal/clients/ssh"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
	"github.com/nvidia/dante/src/vm/internal/domain"
	"github.com/nvidia/dante/src/vm/internal/identity"
	"github.com/nvidia/dante/src/vm/internal/shell"
	"github.com/nvidia/dante/src/vm/internal/state"
)

func newLiveShellFactory() ShellFactory {
	return func(store *state.Store) PrepareResolvedMachineShell {
		return func(ctx context.Context, machine domain.Machine, remoteCommand []string) (MachineShellSession, error) {
			sshIdentity, err := identity.Ensure(ctx, filepath.Join(store.Dir(), "ssh"))
			if err != nil {
				return nil, err
			}
			executable, err := os.Executable()
			if err != nil {
				return nil, &diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "vm executable path could not be determined", Hint: "retry using the repository-built vm executable", Cause: err}
			}
			command := append([]string(nil), remoteCommand...)
			return func(sessionCtx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
				client := shell.Client{
					VMExecutable: executable,
					Identity:     sshIdentity,
					SSH:          toolssh.NewLive(stdin, stdout, stderr),
				}
				return client.Open(sessionCtx, machine, command)
			}, nil
		}
	}
}
