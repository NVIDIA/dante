// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"fmt"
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
	if !imageDigest.MatchString(digest) {
		return Result{}, false, fmt.Errorf("cached RMS pull did not report a registry image digest")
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
		_, checkoutErr := c.remote.Run(chartCtx, checkoutScript, map[string]string{"RMS_REPOSITORY": req.Repository, "RMS_REVISION": req.Revision, "RMS_SOURCE": req.SourcePath})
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
	req.ImageRepository = "localhost:32000/rms-api"
	req.ImageTag = "dante-cache" + strings.TrimPrefix(digest, req.ImageRepository)
	result, err := c.deployHelm(ctx, req)
	result.Repository, result.SourcePath, result.ChartPath = req.Repository, req.SourcePath, originalChart
	result.Revision = marker(output, "DANTE_RMS_REVISION")
	if result.Revision == "" || result.Revision == "<no value>" {
		result.Revision = req.Revision
	}
	result.Image = digest
	return result, true, err
}

const cachedDeploymentScript = `
set -euo pipefail
platform="$(docker version --format '{{.Server.Os}}/{{.Server.Arch}}')"
image=localhost:32000/rms-api:dante-cache
if dante_pull_cached_image "$RMS_CACHE_IMAGE" "$platform" "$image"; then
  :
else
  status=$?
  if [ "$status" -eq 3 ]; then printf 'DANTE_RMS_CACHE_MISS=true\n'; exit 0; fi
  exit "$status"
fi
timeout --foreground --kill-after=15s 10m microk8s enable registry
for attempt in $(seq 1 60); do
  if curl --connect-timeout 5 --max-time 10 --noproxy '*' -fsS http://localhost:32000/v2/ >/dev/null; then break; fi
  [ "$attempt" -lt 60 ] || { echo 'MicroK8s registry did not become ready' >&2; exit 1; }
  sleep 2
done
timeout --foreground --kill-after=15s 20m docker push "$image"
digest="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image" | grep '^localhost:32000/rms-api@sha256:' | head -n1)"
printf 'DANTE_RMS_IMAGE=%s\n' "$digest"
printf 'DANTE_RMS_REVISION=%s\n' "$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$image")"
`
