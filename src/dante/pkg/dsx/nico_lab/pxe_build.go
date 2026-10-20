// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
)

//go:embed assets/pxe/cargo-wrapper.sh
var pxeCargoWrapper string

//go:embed assets/pxe/prepare-builder.py
var pxeBuilderAdapter string

func renderPXEBuildPreflight(req BuildImagesRequest) string {
	if req.Target != "images-all" {
		return ""
	}
	script := `for source_file in dev/docker/Dockerfile.pxe-build-container pxe/mkosi/bin/mkosi pxe/ipxe/upstream/src/Makefile; do
  [ -f "${root}/${source_file}" ] || {
    echo "images-all requires ${source_file}; use a source revision with the native PXE builder and initialize its recursive submodules" >&2
    exit 1
  }
done
`
	if !req.DPFEnabled {
		script += `[ -S /var/run/docker.sock ] || { echo 'physical BFB builds require the local Docker socket for upstream nested compiler containers' >&2; exit 1; }
` + requireLocalBFBDockerScript + `
for source_file in dev/docker/Dockerfile.build-artifacts-container-cross-aarch64 bluefield/Makefile.toml pxe/Makefile.toml pxe/wget_deb_urls; do
  [ -f "${root}/${source_file}" ] || {
    echo "physical BFB build input missing: ${source_file}" >&2
    exit 1
  }
done
`
	}
	return script
}

func renderPXEBuildCommands(req BuildImagesRequest, architecture string) string {
	if req.Target != "images-all" {
		return ""
	}
	local := req.Registry + "/nico-pxe-builder:" + req.Tag
	var script strings.Builder
	script.WriteString("dante_pxe_builder_cached=false\n")
	if req.ImageRegistry.Enabled() {
		ref, err := req.ImageRegistry.Resolve("nico-pxe-builder", imageRepositoryName("nico-pxe-builder"), req.Tag)
		if err != nil {
			// ImageInventory validates the same reference before this is executed.
			return "echo " + shellQuote(err.Error()) + " >&2\nexit 1\n"
		}
		script.WriteString(imagecache.ShellHelpers())
		fmt.Fprintf(&script, "if dante_pull_cached_image %s %s %s; then\n dante_pxe_builder_cached=true\nelse\n cache_status=$?\n [ \"${cache_status}\" -eq 3 ] || exit \"${cache_status}\"\nfi\n", shellQuote(ref), shellQuote("linux/"+architecture), shellQuote(local))
	}
	fmt.Fprintf(&script, `if [ "${dante_pxe_builder_cached}" != true ]; then
 mkdir -p "${root}/target/dante-pxe"
 printf '%%s' %s | base64 -d >"${root}/target/dante-pxe/prepare-builder.py"
 python3 "${root}/target/dante-pxe/prepare-builder.py" \
  "${root}/dev/docker/Dockerfile.pxe-build-container" "${root}/target/dante-pxe/Dockerfile.pxe-build-container"
 docker buildx build --builder "${builder_name}" --platform %s --load \
  --file "${root}/target/dante-pxe/Dockerfile.pxe-build-container" --tag %s "${root}/dev/docker"
fi
docker push %s
export DANTE_NICO_HOST_CARGO="$(command -v cargo || true)"
export DANTE_NICO_PXE_SOURCE="${root}"
export DANTE_NICO_PXE_BUILDER=%s
dante_pxe_wrapper="${root}/target/dante-pxe/cargo-wrapper"
mkdir -p "${dante_pxe_wrapper}"
printf '%%s' %s | base64 -d >"${dante_pxe_wrapper}/cargo"
chmod 0755 "${dante_pxe_wrapper}/cargo"
export PATH="${dante_pxe_wrapper}:${PATH}"
`, shellQuote(base64.StdEncoding.EncodeToString([]byte(pxeBuilderAdapter))), shellQuote("linux/"+architecture), shellQuote(local), shellQuote(local), shellQuote(local), shellQuote(base64.StdEncoding.EncodeToString([]byte(pxeCargoWrapper))))
	return script.String()
}
