// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"
)

//go:embed assets/pxe/docker-cache-wrapper.sh
var dockerCacheWrapper string

func renderBaseImageCacheCommands(req BuildImagesRequest) string {
	if !req.ImageRegistry.Enabled() {
		return renderDockerBuildWrapper(req)
	}
	var script strings.Builder
	script.WriteString(imageCacheShellHelpers(req))
	script.WriteString(renderRegistryCopyHelpers(req.RegistryInsecure, insecureRegistryHost(req.Registry, req.RegistryInsecure)))
	script.WriteString("export DANTE_NICO_CACHED_BUILD_TAGS=''\n")
	for _, spec := range baseImageInventory(req) {
		ref, err := resolveBaseImageReference(req, spec)
		if err != nil {
			return "echo " + shellQuote(err.Error()) + " >&2\nexit 1\n"
		}
		local := localImageReference(req, spec)
		fmt.Fprintf(&script, `if dante_registry_image_exists %s; then
 dante_nico_copy_from_cache %s %s
 DANTE_NICO_CACHED_BUILD_TAGS+=" "%s
else
 cache_status=$?
 [ "${cache_status}" -eq 3 ] || exit "${cache_status}"
fi
`, shellQuote(ref), shellQuote(ref), shellQuote(local), shellQuote(local))
	}
	if req.Target == "images-all" && !(req.SinglePlatform && req.Architecture == "arm64") {
		ref, err := req.ImageRegistry.Resolve("machine-validation-runner", "machine-validation-runner", req.Tag)
		if err != nil {
			return "echo " + shellQuote(err.Error()) + " >&2\nexit 1\n"
		}
		local := "machine-validation-runner:" + req.Tag
		fmt.Fprintf(&script, `if dante_pull_cached_image %s linux/amd64 %s; then
 DANTE_NICO_CACHED_BUILD_TAGS+=" "%s
else
 cache_status=$?
 [ "${cache_status}" -eq 3 ] || exit "${cache_status}"
fi
`, shellQuote(ref), shellQuote(local), shellQuote(local))
	}
	script.WriteString(renderDockerBuildWrapper(req))
	return script.String()
}

func renderDockerBuildWrapper(req BuildImagesRequest) string {
	if !req.ImageRegistry.Enabled() && req.PackagingBuilderName == "" {
		return ""
	}
	return fmt.Sprintf(`export DANTE_NICO_DOCKER="$(command -v docker)"
export DANTE_NICO_BUILD_SOURCE="${root}"
export DANTE_NICO_PACKAGING_BUILDER=%s
if [ -n "${DANTE_NICO_PACKAGING_BUILDER}" ]; then
 docker buildx inspect --bootstrap "${DANTE_NICO_PACKAGING_BUILDER}" >/dev/null
fi
dante_docker_wrapper="${root}/target/dante-build-wrappers"
mkdir -p "${dante_docker_wrapper}"
printf '%%s' %s | base64 -d >"${dante_docker_wrapper}/docker"
chmod 0755 "${dante_docker_wrapper}/docker"
export PATH="${dante_docker_wrapper}:${PATH}"
`, shellQuote(req.PackagingBuilderName), shellQuote(base64.StdEncoding.EncodeToString([]byte(dockerCacheWrapper))))
}
