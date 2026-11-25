// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// PublishRequest selects a source checkout for standalone RMS publication.
type PublishRequest struct {
	Repository, Revision, SourcePath, Platform string
	ImageRegistry                              cachetypes.Config
}

// Publish prepares the RMS image without requiring MicroK8s or deploying a chart.
func Publish(ctx context.Context, req PublishRequest) (string, error) {
	image, err := req.ImageRegistry.Resolve("rms", "rms-api", cacheRevisionTag(req.Revision))
	if err != nil {
		return "", err
	}
	if req.Platform == "" {
		req.Platform = "linux/arm64"
	}
	if req.Platform != "linux/arm64" && req.Platform != "linux/amd64" {
		return "", fmt.Errorf("RMS platform must be linux/arm64 or linux/amd64")
	}
	if req.Repository == "" {
		req.Repository = DefaultRepository
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return image, dante_exec.RecordActionEvent("publish RMS image", map[string]interface{}{"image": image, "repository": req.Repository, "revision": req.Revision, "platform": req.Platform})
	}
	// Resolve before source access: an existing image needs no checkout.
	sourceValid := gitRevision.MatchString(req.Revision) && !strings.Contains(req.Revision, "..") && path.IsAbs(req.SourcePath) && path.Clean(req.SourcePath) == req.SourcePath && req.SourcePath != "/"
	if strings.ContainsAny(req.Repository+req.SourcePath, "\x00\r\n") || strings.HasPrefix(req.Repository, "-") {
		return "", fmt.Errorf("invalid RMS source configuration")
	}
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return "", err
	}
	command := dante_exec.CommandContext(ctx, "bash", "-c", imagecache.ShellHelpers()+standalonePublishScript)
	command.Env = append(os.Environ(), "RMS_IMAGE="+image, "RMS_PLATFORM="+req.Platform, "RMS_REPOSITORY="+req.Repository, "RMS_REVISION="+req.Revision, "RMS_SOURCE="+req.SourcePath, fmt.Sprintf("RMS_SOURCE_VALID=%t", sourceValid))
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("publish RMS image: %w", err)
	}
	return image, nil
}

const standalonePublishScript = `
set -euo pipefail
if dante_pull_cached_image "$RMS_IMAGE" "$RMS_PLATFORM"; then exit 0; else status=$?; [ "$status" -eq 3 ] || exit "$status"; fi
[ "$RMS_SOURCE_VALID" = true ] || { echo 'RMS source revision and absolute checkout path are required for a missing image' >&2; exit 1; }
export GIT_TERMINAL_PROMPT=0
if [ ! -e "$RMS_SOURCE" ]; then mkdir -p "$(dirname "$RMS_SOURCE")"; git clone -- "$RMS_REPOSITORY" "$RMS_SOURCE"; fi
[ "$(git -C "$RMS_SOURCE" config --get remote.origin.url)" = "$RMS_REPOSITORY" ] || { echo 'RMS source origin mismatch' >&2; exit 1; }
[ -z "$(git -C "$RMS_SOURCE" status --porcelain --untracked-files=all)" ] || { echo 'RMS source has local changes' >&2; exit 1; }
git -C "$RMS_SOURCE" fetch origin "$RMS_REVISION"
git -C "$RMS_SOURCE" checkout --detach FETCH_HEAD
sha="$(git -C "$RMS_SOURCE" rev-parse HEAD)"
docker build --platform "$RMS_PLATFORM" --target release --build-arg "VERGEN_GIT_SHA=$sha" --build-arg "VERGEN_GIT_DESCRIBE=$RMS_REVISION" -t "$RMS_IMAGE" "$RMS_SOURCE"
docker push "$RMS_IMAGE"
`

func cacheRevisionTag(revision string) string {
	if commitSHA.MatchString(revision) {
		return revision[:12]
	}
	if strings.HasPrefix(revision, "v") && strings.Contains(revision, ".") && gitRevision.MatchString(revision) && !strings.Contains(revision, "/") {
		return revision
	}
	return ""
}
