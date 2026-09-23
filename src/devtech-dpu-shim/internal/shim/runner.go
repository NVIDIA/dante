// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package shim

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Runner isolates the host tools which form the simulated hardware boundary.
type Runner interface {
	Run(context.Context, string, ...string) (string, error)
}

type OSRunner struct{}

func (OSRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	command, arguments := name, args
	switch os.Getenv("NICO_HARDWARE_SHIM_HOST_COMMANDS") {
	case "", "false":
	case "true":
		// The native HBN pod owns this process, while its real systemd,
		// podman and network operations must target the simulated DPU VM.
		// hostPID exposes the VM's PID 1. Enter its root as well as its
		// mount namespace so commands use the VM's binaries and libraries.
		// Resolve cwd after entry; --wd would retain the container's root
		// directory, which host processes cannot resolve with getcwd.
		command = "nsenter"
		arguments = append([]string{
			"--mount=/proc/1/ns/mnt", "--net=/proc/1/ns/net",
			"--root=/proc/1/root", "--wdns=/", "--", name,
		}, args...)
	default:
		return "", fmt.Errorf("NICO_HARDWARE_SHIM_HOST_COMMANDS must be true or false")
	}
	output, err := exec.CommandContext(ctx, command, arguments...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("run %s: %w: %s", name, err, strings.TrimSpace(string(output)))
	}
	return string(output), nil
}
