// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package build_nico_simulator_images

import cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"

type Config struct {
	WorkDirectory      string            `yaml:"work_directory" helptext:"Build overlays and default Bazel cache directory; defaults to .dante-simulator-build under source_root"`
	BuilderName        string            `yaml:"builder_name" helptext:"Existing dedicated Buildx builder for RMS and fleet network images"`
	SkipStratum        *bool             `yaml:"skip_stratum" default:"false" helptext:"Build RMS and the optional fleet network image without fetching or building Stratum Sim"`
	GitConfigPath      string            `yaml:"git_config_path" helptext:"Optional build-host Git config for private dependency mirrors; scoped to the build and forwarded to Bazel repository rules"`
	ImageRegistry      cachetypes.Config `yaml:"image_registry" helptext:"Published container cache; inherits global image_registry and supports per-image repository, path and tag overrides"`
	BuildFleetNetwork  *bool             `yaml:"build_fleet_network" default:"false" helptext:"Also build and publish the Python/iproute2 runtime used by deploy-devlab"`
	StratumPatchPath   string            `yaml:"stratum_patch_path" helptext:"Optional build-host patch path applied only during the build"`
	StratumPatchSHA256 string            `yaml:"stratum_patch_sha256" helptext:"Required SHA256 for the optional patch; included in the image tag and result"`
	BazelCachePath     string            `yaml:"bazel_cache_path" helptext:"Optional build-host Bazel cache directory"`
	Skip               *bool             `yaml:"skip" default:"false" helptext:"Skip simulator source builds"`
	SourceRoot         string            `yaml:"source_root" helptext:"Remote parent directory for clean stratum and nv-rms checkouts"`
	StratumRepository  string            `yaml:"stratum_repository" helptext:"Authorized Stratum Git repository URL"`
	StratumRevision    string            `yaml:"stratum_revision" helptext:"Full immutable Stratum commit ID"`
	RMSRepository      string            `yaml:"rms_repository" default:"https://github.com/NVIDIA/nv-rms.git" helptext:"RMS Git repository URL"`
	RMSRevision        string            `yaml:"rms_revision" helptext:"Full immutable RMS commit ID"`
	Registry           string            `yaml:"registry" helptext:"Build-host Docker registry repository prefix"`
	BazelPath          string            `yaml:"bazel_path" default:"bazel" helptext:"Build-host Bazel executable matching Stratum .bazelversion"`
	Jobs               int               `yaml:"jobs" default:"4" helptext:"Concurrent compiler jobs, 1 to 64"`
	TimeoutSeconds     int               `yaml:"timeout_seconds" default:"2700" helptext:"Deadline per source build, up to 14400 seconds"`
}
type Result struct {
	NetworkImage       string `yaml:"network_image"`
	StratumPatchSHA256 string `yaml:"stratum_patch_sha256,omitempty"`
	Planned            bool   `yaml:"planned"`
	StratumRevision    string `yaml:"stratum_revision"`
	RMSRevision        string `yaml:"rms_revision"`
	StratumImage       string `yaml:"stratum_image"`
	RMSImage           string `yaml:"rms_image"`
}
