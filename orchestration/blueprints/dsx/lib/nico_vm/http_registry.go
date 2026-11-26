// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_vm

import (
	"encoding/base64"
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	"strings"
)

// Restrict HTTP manifest lookup to this workspace's explicitly selected registry.
func allowHTTPBuildRegistry(env map[string]string, repository string) {
	if repository == "" {
		return
	}
	host := strings.SplitN(repository, "/", 2)[0]
	env["DANTE_DPF_IMAGE_CACHE_HELPERS"] = base64.StdEncoding.EncodeToString([]byte(imagecache.ShellHelpersForInsecureRegistry(host)))
}
