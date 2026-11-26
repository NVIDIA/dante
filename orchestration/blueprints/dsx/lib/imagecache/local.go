// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func Quote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

// Pull returns false only for a registry-confirmed missing manifest.
func Pull(reference, platform, localReference string) (bool, error) {
	if danteexec.DefaultExecMode == "dry-run" {
		return false, danteexec.RecordActionEvent("resolve DSX registry image", map[string]any{"reference": reference, "platform": platform, "local_reference": localReference})
	}
	command := danteexec.Command("bash", "-c", ShellHelpers()+"\ndante_pull_cached_image "+Quote(reference)+" "+Quote(platform)+" "+Quote(localReference))
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	err := command.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("pull registry image %s: %w", reference, err)
	}
	return true, nil
}

// Publish retains an existing remote tag and publishes only a missing image.
func Publish(localReference, reference string) error {
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("publish DSX registry image", map[string]any{"reference": reference, "local_reference": localReference})
	}
	command := danteexec.Command("bash", "-c", ShellHelpers()+"\ndante_publish_cached_image "+Quote(localReference)+" "+Quote(reference))
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}
