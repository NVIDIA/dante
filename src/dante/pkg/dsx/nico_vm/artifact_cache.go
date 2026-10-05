// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

// VMArtifactCacheEnvironment shares the selected registry namespace with vmctl.
// Credentials continue to use the existing authenticated Docker keychain.
func VMArtifactCacheEnvironment(config cachetypes.Config) (map[string]string, error) {
	env := map[string]string{"DANTE_VM_ARTIFACT_REGISTRY": "", "DANTE_VM_ARTIFACT_PUBLISH": "false"}
	if config.Repository == "" {
		return env, nil
	}
	if _, err := config.Resolve("vm-artifacts", "vm-artifacts", "validation"); err != nil {
		return nil, err
	}
	env["DANTE_VM_ARTIFACT_REGISTRY"] = strings.TrimRight(config.Repository, "/")
	env["DANTE_VM_ARTIFACT_PUBLISH"] = strconv.FormatBool(config.ArtifactPublish != nil && *config.ArtifactPublish)
	return env, nil
}
