// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
)

func (c Client) deployCachedImage(ctx context.Context, req Request, image string) (Result, bool, error) {
	pullCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if err := imagecache.AuthenticateRemote(req.ImageRegistry, func(script string, env map[string]string) error {
		_, err := c.remote.Run(pullCtx, script, env)
		return err
	}); err != nil {
		return Result{}, false, fmt.Errorf("authenticate RMS image registry: %w", err)
	}
	output, err := c.remote.Run(pullCtx, imagecache.ShellHelpers()+cachedDeploymentScript, map[string]string{"RMS_CACHE_IMAGE": image})
	if err != nil {
		return Result{}, false, fmt.Errorf("prepare cached RMS image: %w", err)
	}
	if marker(output, "DANTE_RMS_CACHE_MISS") == "true" {
		return Result{}, false, nil
	}
	digest := marker(output, "DANTE_RMS_IMAGE")
	repository, tag, err := pinnedRegistryImage(image, digest)
	if err != nil {
		return Result{}, false, fmt.Errorf("cached RMS pull: %w", err)
	}
	// The deployment chart is an independent prerequisite and may be supplied
	// as a packaged chart_path.
	if _, err := c.Kube.Helm(ctx, nil, "show", "chart", req.ChartPath); err != nil {
		// Source-backed workflows also obtain their Helm chart from this checkout.
		// Fetch it only when absent; the already-pulled image is never rebuilt.
		if req.ChartPath != req.SourcePath+"/helm" {
			return Result{}, true, fmt.Errorf("cached RMS image is available but its deployment chart is not; prepare chart_path: %w", err)
		}
		chartCtx, cancel := context.WithTimeout(ctx, 35*time.Minute)
		_, checkoutErr := c.remote.Run(chartCtx, checkoutScript, map[string]string{"RMS_REPOSITORY": req.Repository, "RMS_REVISION": req.Revision, "RMS_SOURCE": req.SourcePath, "RMS_CACHE_IMAGE": image})
		cancel()
		if checkoutErr != nil {
			return Result{}, true, fmt.Errorf("checkout cached RMS image's Helm chart: %w", checkoutErr)
		}
		if _, err := c.Kube.Helm(ctx, nil, "show", "chart", req.ChartPath); err != nil {
			return Result{}, true, fmt.Errorf("inspect cached RMS deployment chart: %w", err)
		}
	}
	originalChart := req.ChartPath
	req, cleanupChart, err := c.prepareDeploymentChart(ctx, req)
	if err != nil {
		return Result{}, true, err
	}
	defer cleanupChart()
	req.ImageRepository = repository
	req.ImageTag = tag
	result, err := c.deployHelm(ctx, req)
	result.Repository, result.SourcePath, result.ChartPath = req.Repository, req.SourcePath, originalChart
	result.Revision = marker(output, "DANTE_RMS_REVISION")
	if result.Revision == "" || result.Revision == "<no value>" {
		result.Revision = req.Revision
	}
	result.Image = digest
	return result, true, err
}

var registryDigestHash = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Keep the selected repository and tag, and accept a digest only from that
// repository. A registry port is not an image tag separator.
func pinnedRegistryImage(image, digest string) (string, string, error) {
	separator := strings.LastIndex(image, ":")
	if strings.Contains(image, "@") || separator <= strings.LastIndex(image, "/") {
		return "", "", fmt.Errorf("RMS selection requires a versioned image tag")
	}
	repository, tag := image[:separator], image[separator+1:]
	if !imageRepository.MatchString(repository) || !imageTag.MatchString(tag) {
		return "", "", fmt.Errorf("RMS selection requires a valid repository and versioned tag")
	}
	hash, sameRepository := strings.CutPrefix(digest, repository+"@")
	if !sameRepository || !registryDigestHash.MatchString(hash) {
		return "", "", fmt.Errorf("RMS pull or build did not report the selected registry image digest")
	}
	return repository, tag + "@" + hash, nil
}

const cachedDeploymentScript = `
set -euo pipefail
platform="$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}')"
image="$RMS_CACHE_IMAGE"
if dante_pull_cached_image "$image" "$platform"; then
  :
else
  status=$?
  if [ "$status" -eq 3 ]; then printf 'DANTE_RMS_CACHE_MISS=true\n'; exit 0; fi
  exit "$status"
fi
repository="${image%:*}"
digest="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image" | awk -v prefix="$repository@sha256:" 'index($0,prefix)==1 {print; exit}')"
printf 'DANTE_RMS_IMAGE=%s\n' "$digest"
printf 'DANTE_RMS_REVISION=%s\n' "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")"
`
