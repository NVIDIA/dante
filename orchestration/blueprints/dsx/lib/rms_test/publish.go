// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// ImagePath preserves the image names used by the embedded RMS test Compose
// recipe. Catalog keys remain stable even when the runner's image name differs.
func ImagePath(key string) string {
	if key == "rms-test-runner" {
		return "dante-local-run"
	}
	return key
}

// PublishImagesRequest selects the sources and outputs of a standalone RMS test image build.
type PublishImagesRequest struct {
	RuntimeDir, DanteSourcePath, DeviceSourcePath, DeviceRevision string
	RMSPath, RMSRevision, Platform                                string
	ImageRegistry                                                 cachetypes.Config
	Images                                                        []string
}

func shellQuote(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'" }

func pullCached(ctx context.Context, image, platform, local string) (bool, error) {
	command := dante_exec.CommandContext(ctx, "bash", "-c", imagecache.ShellHelpers()+"\ndante_pull_cached_image "+shellQuote(image)+" "+shellQuote(platform)+" "+shellQuote(local)+"\n")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		var status interface{ ExitCode() int }
		if errors.As(err, &status) && status.ExitCode() == 3 {
			return false, nil
		}
		return false, fmt.Errorf("pull cached image %s: %w", image, err)
	}
	return true, nil
}

func publishCached(ctx context.Context, local, image string) error {
	command := dante_exec.CommandContext(ctx, "bash", "-c", imagecache.ShellHelpers()+"\ndante_publish_cached_image "+shellQuote(local)+" "+shellQuote(image)+"\n")
	command.Stdout, command.Stderr = os.Stdout, os.Stderr
	return command.Run()
}

// PublishImages prepares selected RMS test images without starting Compose or Kubernetes.
// Published images are also tagged with the established local Compose names.
func PublishImages(ctx context.Context, req PublishImagesRequest) (map[string]string, error) {
	if req.Platform == "" {
		req.Platform = "linux/arm64"
	}
	if req.Platform != "linux/arm64" && req.Platform != "linux/amd64" {
		return nil, fmt.Errorf("RMS test platform must be linux/arm64 or linux/amd64")
	}
	if len(req.Images) == 0 {
		req.Images = []string{"rms-test-service", "rms-test-device-environment", "rms-test-runner"}
	}
	refs := map[string]string{}
	aliases := map[string]string{"rms-test-service": requestedRMSImage(), "rms-test-device-environment": requestedDeviceEnvironmentImage(), "rms-test-runner": requestedRunnerImage()}
	for _, key := range req.Images {
		if _, ok := aliases[key]; !ok {
			return nil, fmt.Errorf("unknown RMS test image %q", key)
		}
		ref, err := req.ImageRegistry.Resolve(key, ImagePath(key), testImageTag(key, req.RMSRevision, req.DeviceRevision))
		if err != nil {
			return nil, err
		}
		refs[key] = ref
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return refs, dante_exec.RecordActionEvent("publish RMS test images", map[string]interface{}{"images": refs, "platform": req.Platform})
	}
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return nil, err
	}
	runtime := ""
	for _, key := range req.Images {
		image := refs[key]
		found, err := pullCached(ctx, image, req.Platform, aliases[key])
		if err != nil {
			return nil, err
		}
		if found {
			continue
		}
		if runtime == "" {
			if req.RuntimeDir == "" {
				return nil, fmt.Errorf("runtime_dir is required to build a missing RMS test image")
			}
			runtime, _, err = stageRuntime(Request{RuntimeDir: req.RuntimeDir})
			if err != nil {
				return nil, err
			}
		}
		switch key {
		case "rms-test-device-environment":
			revision, err := validateCheckout(ctx, "device environment", req.DeviceSourcePath, req.DeviceRevision)
			if err != nil {
				return nil, err
			}
			err = buildDeviceImage(ctx, MicroK8sPublishRequest{DeviceSourcePath: req.DeviceSourcePath, DeviceRevision: revision, Platform: req.Platform}, runtime, aliases[key])
			if err != nil {
				return nil, err
			}
		case "rms-test-runner":
			if req.DanteSourcePath == "" {
				return nil, fmt.Errorf("dante_source_path is required to build the RMS test runner")
			}
			if err := buildRunnerImage(ctx, MicroK8sPublishRequest{DanteSourcePath: req.DanteSourcePath, Platform: req.Platform}, runtime, aliases[key]); err != nil {
				return nil, err
			}
		case "rms-test-service":
			if _, err := validateCheckout(ctx, "RMS", req.RMSPath, req.RMSRevision); err != nil {
				return nil, err
			}
			command := dante_exec.CommandContext(ctx, "docker", "build", "--platform", req.Platform, "--target", "release", "-f", filepath.Join(runtime, "docker", "Dockerfile.rms"), "-t", aliases[key], req.RMSPath)
			command.Stdout, command.Stderr = os.Stdout, os.Stderr
			if err := command.Run(); err != nil {
				return nil, fmt.Errorf("build RMS test service: %w", err)
			}
		}
		if err := publishCached(ctx, aliases[key], image); err != nil {
			return nil, fmt.Errorf("publish %s: %w", key, err)
		}
	}
	return refs, nil
}

func prepareMicroK8sImage(ctx context.Context, req MicroK8sPublishRequest, runtime, local, key string) error {
	build := func() error {
		if key == "rms-test-runner" {
			return buildRunnerImage(ctx, req, runtime, local)
		}
		return buildDeviceImage(ctx, req, runtime, local)
	}
	if !req.ImageRegistry.Enabled() {
		return build()
	}
	platform := req.Platform
	if platform == "" {
		platform = "linux/arm64"
	}
	if platform != "linux/arm64" && platform != "linux/amd64" {
		return fmt.Errorf("RMS test platform must be linux/arm64 or linux/amd64")
	}
	ref, err := req.ImageRegistry.Resolve(key, ImagePath(key), testImageTag(key, "", req.DeviceRevision))
	if err != nil {
		return err
	}
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return err
	}
	found, err := pullCached(ctx, ref, platform, local)
	if err != nil || found {
		return err
	}
	if err := build(); err != nil {
		return err
	}
	return publishCached(ctx, local, ref)
}

func (c MicroK8sClient) publishCachedImages(parent context.Context, req MicroK8sPublishRequest) (MicroK8sPublishResult, error) {
	result := MicroK8sPublishResult{DeviceRevision: req.DeviceRevision}
	if req.RuntimeDir == "" {
		return result, fmt.Errorf("RMS test runtime directory is required")
	}
	ctx, cancel := context.WithTimeout(parent, durationOrDefault(req.Timeout, 4*time.Hour))
	defer cancel()
	runtime, digest, err := stageRuntime(Request{RuntimeDir: req.RuntimeDir})
	if err != nil {
		return result, err
	}
	result.RuntimeSHA256 = digest
	platform := req.Platform
	if platform == "" {
		platform = "linux/arm64"
	}
	req.Platform = platform
	if platform != "linux/arm64" && platform != "linux/amd64" {
		return result, fmt.Errorf("RMS test platform must be linux/arm64 or linux/amd64")
	}
	if err := imagecache.AuthenticateLocal(req.ImageRegistry); err != nil {
		return result, err
	}
	for _, key := range []string{"rms-test-device-environment", "rms-test-runner"} {
		ref, err := req.ImageRegistry.Resolve(key, ImagePath(key), testImageTag(key, "", req.DeviceRevision))
		if err != nil {
			return result, err
		}
		name := "dante-rms-device"
		if key == "rms-test-runner" {
			name = "dante-rms-test-runner"
		}
		sum := sha256.Sum256([]byte(ref + digest))
		local := "localhost:32000/" + name + ":" + fmt.Sprintf("%x", sum)[:24]
		found, err := pullCached(ctx, ref, platform, local)
		if err != nil {
			return result, err
		}
		if !found {
			if key == "rms-test-device-environment" {
				revision, err := validateCheckout(ctx, "device environment", req.DeviceSourcePath, req.DeviceRevision)
				if err != nil {
					return result, err
				}
				req.DeviceRevision = revision
				result.DeviceRevision = revision
				if err := buildDeviceImage(ctx, req, runtime, local); err != nil {
					return result, err
				}
			} else {
				if req.DanteSourcePath == "" {
					return result, fmt.Errorf("dante_source_path is required for a missing RMS runner image")
				}
				if err := buildRunnerImage(ctx, req, runtime, local); err != nil {
					return result, err
				}
			}
			if err := publishCached(ctx, local, ref); err != nil {
				return result, err
			}
		}
		if key == "rms-test-device-environment" && result.DeviceRevision == "" {
			inspect := dante_exec.CommandContext(ctx, "docker", "image", "inspect", local, "--format", "{{index .Config.Labels \"org.opencontainers.image.revision\"}}")
			output, err := inspect.Output()
			if err != nil {
				return result, err
			}
			result.DeviceRevision = strings.TrimSpace(string(output))
			if result.DeviceRevision == "" || result.DeviceRevision == "<no value>" {
				return result, fmt.Errorf("cached device image has no source revision label; configure device_revision")
			}
		}
		published, err := c.publishImage(ctx, local)
		if err != nil {
			return result, err
		}
		if key == "rms-test-runner" {
			result.RunnerImage = published
		} else {
			result.DeviceImage = published
		}
	}
	result.Executed, result.Published = true, true
	return result, nil
}

func testImageTag(key, rmsRevision, deviceRevision string) string {
	revision := ""
	switch key {
	case "rms-test-service":
		revision = rmsRevision
	case "rms-test-device-environment":
		revision = deviceRevision
	}
	if regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(revision) {
		return revision[:12]
	}
	return ""
}
