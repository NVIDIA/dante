// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"fmt"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

// VMArtifactCacheEnvironment shares the selected registry namespace with vmctl.
// Credentials continue to use the existing authenticated Docker keychain.
func VMArtifactCacheEnvironment(config cachetypes.Config) (map[string]string, error) {
	env := map[string]string{"DANTE_VM_ARTIFACT_REGISTRY": "", "DANTE_VM_ARTIFACT_PUBLISH": "false", "DANTE_VM_ARTIFACT_TAG": ""}
	publish := config.ArtifactPublish != nil && *config.ArtifactPublish
	if config.ArtifactTag != "" && publish {
		return nil, fmt.Errorf("published artifact bundles are read-only; artifact_tag cannot be combined with artifact_publish")
	}
	if config.Repository == "" {
		if config.ArtifactTag != "" {
			return nil, fmt.Errorf("artifact_tag requires image_registry.repository")
		}
		return env, nil
	}
	selection := cachetypes.Config{Repository: config.Repository, Tag: config.ArtifactTag}
	if _, err := selection.Resolve("vm-artifacts", "vm-artifacts", "validation"); err != nil {
		return nil, err
	}
	env["DANTE_VM_ARTIFACT_REGISTRY"] = strings.TrimRight(config.Repository, "/")
	env["DANTE_VM_ARTIFACT_PUBLISH"] = strconv.FormatBool(publish)
	env["DANTE_VM_ARTIFACT_TAG"] = config.ArtifactTag
	return env, nil
}
