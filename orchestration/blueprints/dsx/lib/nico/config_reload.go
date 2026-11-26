// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	_ "embed"
	"fmt"

	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

//go:embed assets/reload-config.py
var reloadConfigScript string

// ReloadReleaseConfig rolls out release-owned Deployments when their mounted
// ConfigMaps change, including charts that omit pod-template checksums.
func (c Client) ReloadReleaseConfig(namespace, release string) error {
	if namespace == "" || release == "" {
		return fmt.Errorf("configuration reload requires namespace and release")
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("reload NICo release configuration", map[string]any{"namespace": namespace, "release": release})
	}
	if !c.remote {
		return fmt.Errorf("NICo configuration reload requires a remote client")
	}
	script := "python3 - " + shellQuote(namespace) + " " + shellQuote(release) + " <<'DANTE_RELOAD_CONFIG'\n" + reloadConfigScript + "\nDANTE_RELOAD_CONFIG\n"
	if _, err := c.remoteScript(c.withRemoteKubeconfig(script), nil); err != nil {
		return fmt.Errorf("reload NICo release configuration: %w", err)
	}
	return nil
}
