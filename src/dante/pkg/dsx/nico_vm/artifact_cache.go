// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

// VMArtifactCacheEnvironment shares the selected registry namespace with vmctl.
// Credentials continue to use the existing authenticated Docker keychain.
func VMArtifactCacheEnvironment(config cachetypes.Config) (map[string]string, error) {
	env := map[string]string{"DANTE_VM_ARTIFACT_REGISTRY": "", "DANTE_VM_ARTIFACT_PUBLISH": "false", "DANTE_VM_ARTIFACT_TAG": "", "DANTE_VM_IMAGES_JSON": ""}
	publish := config.ArtifactPublish != nil && *config.ArtifactPublish
	if len(config.VMImages) != 0 {
		if publish || config.Repository == "" {
			return nil, fmt.Errorf("published VM images require a read-only image_registry.repository")
		}
		bmc := "bmc-arm64"
		if _, ok := config.VMImages["bmc-amd64"]; ok {
			bmc = "bmc-amd64"
		}
		names := []string{"host-blank", "host-os", "dpu-target", "dpu-os", "fabric", bmc}
		if _, repositoryMode := config.VMImages["dpu-os"]; !repositoryMode {
			if bmc != "bmc-arm64" {
				return nil, fmt.Errorf("stock-BFB VM images require an ARM64 BMC catalog")
			}
			names = []string{"host-blank", "host-os", "dpu-target", "fabric", bmc}
		}
		if len(config.VMImages) != len(names) {
			return nil, fmt.Errorf("published VM images require the complete five-image stock-BFB or six-image repository catalog")
		}
		pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(strings.TrimRight(config.Repository, "/")) + `/[a-z0-9][a-z0-9_.-]*@sha256:[0-9a-f]{64}$`)
		for _, name := range names {
			if !pattern.MatchString(config.VMImages[name]) {
				return nil, fmt.Errorf("VM image %q requires a pinned digest in the selected repository", name)
			}
		}
		encoded, err := json.Marshal(config.VMImages)
		if err != nil {
			return nil, err
		}
		env["DANTE_VM_IMAGES_JSON"] = string(encoded)
	}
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
