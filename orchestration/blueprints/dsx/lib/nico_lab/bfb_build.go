// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
)

//go:embed assets/pxe/bfb-builder.Dockerfile
var bfbBuilderDockerfile string

//go:embed assets/pxe/bfb-docker-wrapper.sh
var bfbDockerWrapper string

//go:embed assets/pxe/bfb-kernel-overlay.py
var bfbKernelOverlay string

var bfbKernelVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+-[0-9]+-nvidia-64k$`)

func validateBFBKernelVersion(req BuildImagesRequest) error {
	if req.BFBKernelVersion == "" {
		return nil
	}
	if req.Target != "images-all" || req.DPFEnabled {
		return fmt.Errorf("bfb_kernel_version requires physical BFB builds: target images-all with DPF disabled")
	}
	if !bfbKernelVersionPattern.MatchString(req.BFBKernelVersion) {
		return fmt.Errorf("bfb_kernel_version must be an explicit NVIDIA 64K kernel ABI such as 6.8.0-1064-nvidia-64k")
	}
	return nil
}

func renderBFBKernelCommands(req BuildImagesRequest) string {
	if req.BFBKernelVersion == "" {
		return "export DANTE_NICO_BFB_KERNEL_CONFIG_DIR=''\n"
	}
	if err := validateBFBKernelVersion(req); err != nil {
		return "echo " + shellQuote(err.Error()) + " >&2\nexit 1\n"
	}
	return fmt.Sprintf(`DANTE_NICO_BFB_KERNEL_CONFIG_DIR="$(printf '%%s' %s | base64 -d | python3 - "${root}" %s)"
export DANTE_NICO_BFB_KERNEL_CONFIG_DIR
`, shellQuote(base64.StdEncoding.EncodeToString([]byte(bfbKernelOverlay))), shellQuote(req.BFBKernelVersion))
}

// The BFB task's nested daemon bind mounts require the same local filesystem
// as the outer Docker CLI. Merely finding a local socket does not establish
// that the CLI selected it: an explicit context overrides DOCKER_HOST.
const requireLocalBFBDockerScript = `if [ -n "${DOCKER_CONTEXT:-}" ]; then
 dante_bfb_context="${DOCKER_CONTEXT}"
 dante_bfb_endpoint=$(docker context inspect "${dante_bfb_context}" --format '{{.Endpoints.docker.Host}}')
elif [ -n "${DOCKER_HOST:-}" ]; then
 dante_bfb_endpoint="${DOCKER_HOST}"
else
 dante_bfb_context=$(docker context show)
 dante_bfb_endpoint=$(docker context inspect "${dante_bfb_context}" --format '{{.Endpoints.docker.Host}}')
fi
case "${dante_bfb_endpoint}" in
 unix:///var/run/docker.sock|unix:///run/docker.sock) ;;
 *) echo 'physical BFB builds require the outer Docker CLI to select the local /var/run/docker.sock endpoint; unset a remote DOCKER_HOST or select the local default context' >&2; exit 1 ;;
esac
`

func renderBFBBuildCommands(req BuildImagesRequest, architecture string) string {
	if req.Target != "images-all" || req.DPFEnabled {
		return ""
	}
	var script strings.Builder
	script.WriteString(renderBFBKernelCommands(req))
	fmt.Fprintf(&script, `mkdir -p "${root}/target/dante-pxe/bfb-wrapper"
printf '%%s' %s | base64 -d >"${root}/target/dante-pxe/bfb-builder.Dockerfile"
printf '%%s' %s | base64 -d >"${root}/target/dante-pxe/bfb-wrapper/docker"
chmod 0755 "${root}/target/dante-pxe/bfb-wrapper/docker"
`, shellQuote(base64.StdEncoding.EncodeToString([]byte(bfbBuilderDockerfile))), shellQuote(base64.StdEncoding.EncodeToString([]byte(bfbDockerWrapper))))
	for _, name := range []string{"nico-bfb-builder", "nico-bfb-arm64-builder"} {
		local := req.Registry + "/" + name + ":" + req.Tag
		script.WriteString("dante_bfb_compiler_cached=false\n")
		if req.ImageRegistry.Enabled() {
			ref, err := req.ImageRegistry.Resolve(name, imageRepositoryName(name), req.Tag)
			if err != nil {
				return "echo " + shellQuote(err.Error()) + " >&2\nexit 1\n"
			}
			fmt.Fprintf(&script, `if dante_pull_cached_image %s %s %s; then
 dante_bfb_compiler_cached=true
else
 cache_status=$?
 [ "${cache_status}" -eq 3 ] || exit "${cache_status}"
fi
`, shellQuote(ref), shellQuote("linux/"+architecture), shellQuote(local))
		}
		file := `"${root}/dev/docker/Dockerfile.build-artifacts-container-cross-aarch64"`
		args := ""
		if name == "nico-bfb-builder" {
			file = `"${root}/target/dante-pxe/bfb-builder.Dockerfile"`
			args = " --build-arg " + shellQuote("BASE_IMAGE="+req.Registry+"/nico-pxe-builder:"+req.Tag)
		}
		fmt.Fprintf(&script, `if [ "${dante_bfb_compiler_cached}" != true ]; then
 docker buildx build --builder "${builder_name}" --platform %s --load --file %s --tag %s%s "${root}/dev/docker"
fi
docker push %s
`, shellQuote("linux/"+architecture), file, shellQuote(local), args, shellQuote(local))
	}
	fmt.Fprintf(&script, `docker tag %s build-artifacts-container-cross-aarch64:latest
export DANTE_NICO_BFB_BUILDER=%s
export DANTE_NICO_BFB_PLATFORM=%s
`, shellQuote(req.Registry+"/nico-bfb-arm64-builder:"+req.Tag), shellQuote(req.Registry+"/nico-bfb-builder:"+req.Tag), shellQuote("linux/"+architecture))
	return script.String()
}
