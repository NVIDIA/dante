// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// StratumBuilderRequest selects the native toolchain image built by Stratum's
// deployment fallback. SourcePath is needed only when the published image is absent.
type StratumBuilderRequest struct {
	SourcePath, Revision, Platform string
	ImageRegistry                  cachetypes.Config
}

// StratumBuilderTag distinguishes native compiler images for each platform.
func StratumBuilderTag(revision, platform string) string {
	return revisionTag(revision) + "-" + strings.TrimPrefix(platform, "linux/")
}

// PublishStratumBuilder restores or builds the reusable Stratum toolchain image.
func PublishStratumBuilder(req StratumBuilderRequest) (string, error) {
	return prepareStratumBuilder(run, req)
}

func prepareStratumBuilder(execute commandRunner, req StratumBuilderRequest) (string, error) {
	if !stratumRevisionPattern.MatchString(req.Revision) {
		return "", fmt.Errorf("stratum builder requires a full source commit ID")
	}
	if req.Platform != "linux/arm64" && req.Platform != "linux/amd64" {
		return "", fmt.Errorf("stratum builder platform must be linux/arm64 or linux/amd64")
	}
	image := "stratumsim-rust-builder:" + req.Revision[:12]
	if req.ImageRegistry.Enabled() {
		var err error
		image, err = req.ImageRegistry.Resolve("stratumsim-rust-builder", "stratumsim-rust-builder", StratumBuilderTag(req.Revision, req.Platform))
		if err != nil {
			return "", err
		}
	}
	if danteexec.DefaultExecMode == "dry-run" {
		return image, danteexec.RecordActionEvent("publish Stratum native compiler image", map[string]interface{}{"image": image, "platform": req.Platform})
	}
	if req.ImageRegistry.Enabled() {
		if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
			return "", err
		}
		found, err := cachedPull(execute, image, req.Platform)
		if err != nil || found {
			return image, err
		}
	}
	if req.SourcePath == "" {
		return "", fmt.Errorf("stratum builder source_path is required when its image is absent")
	}
	revision, err := execute(req.SourcePath, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("read Stratum builder source revision: %w", err)
	}
	if revision != req.Revision {
		return "", fmt.Errorf("stratum builder source is %s, expected %s", revision, req.Revision)
	}
	dirty, err := execute(req.SourcePath, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return "", err
	}
	if dirty != "" {
		return "", fmt.Errorf("stratum builder requires an unmodified source checkout")
	}
	work, err := os.MkdirTemp("", "dante-stratum-toolchain-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	dockerfile := filepath.Join(work, "Dockerfile")
	// The upstream toolchain omits the SSH client needed for its private Git
	// dependencies. Keep the pinned checkout clean and add only that prerequisite.
	overlay := "set -e\ncat " + quote(filepath.Join(req.SourcePath, "Dockerfile.stratumsim-rust-builder")) + " > " + quote(dockerfile) + "\n" +
		"cat >> " + quote(dockerfile) + " <<'DANTE_STRATUM_SSH_CLIENT'\nUSER root\nRUN apt-get update && apt-get install -y --no-install-recommends openssh-client util-linux && rm -rf /var/lib/apt/lists/*\nUSER builder\nDANTE_STRATUM_SSH_CLIENT\n"
	if _, err := execute(req.SourcePath, "bash", "-c", overlay); err != nil {
		return "", fmt.Errorf("prepare Stratum toolchain SSH support: %w", err)
	}
	if _, err := execute(req.SourcePath, "docker", "build", "--platform", req.Platform, "--build-arg", "STRATUMSIM_BUILDER_REVISION="+req.Revision, "-t", image, "-f", dockerfile, req.SourcePath); err != nil {
		return "", fmt.Errorf("build Stratum native compiler image: %w", err)
	}
	if req.ImageRegistry.Enabled() {
		if _, err := execute("", "bash", "-c", imagecache.ShellHelpers()+"\ndante_publish_cached_image "+quote(image)+" "+quote(image)); err != nil {
			return "", fmt.Errorf("publish Stratum native compiler image: %w", err)
		}
	}
	return image, nil
}
