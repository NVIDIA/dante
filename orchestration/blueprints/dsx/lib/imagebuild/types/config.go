// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"

// Options selects the source revision and publication destination for a source build.
type Options struct {
	ImageRegistry         cachetypes.Config `yaml:"image_registry" helptext:"Shared image cache selection"`
	PullSecret            string            `yaml:"pull_secret" helptext:"Existing Kubernetes image-pull secret in each deployment namespace; empty creates a dedicated DANTE-owned secret for NVCR cache images when ngc.api_key is set, retaining upstream chart credentials"`
	AdditionalPullSecrets []string          `yaml:"-" json:"-" ignored:"true"`
	GitRef                string            `yaml:"git_ref" helptext:"Required when build_images is true: source branch, tag, or full commit ID"`
	Registry              string            `yaml:"registry" default:"nvcr.io/0494871591892252/devtech-core" helptext:"Destination registry and namespace; the target Docker daemon must already have push credentials"`
	Platform              string            `yaml:"platform" default:"linux/arm64" helptext:"Single Docker build platform: linux/arm64 or linux/amd64; must match the workload nodes"`
}

// StratumOptions selects the source revision and publication destination for
// a locally-built StratumSIM image.
type StratumOptions struct {
	ImageRegistry cachetypes.Config `yaml:"image_registry" helptext:"Shared image cache selection"`
	Repository    string            `yaml:"repository" helptext:"Stratum Git repository (GitLab or GitHub HTTPS or SSH URL, no embedded credentials)"`
	Revision      string            `yaml:"revision" helptext:"Full 40-character immutable Stratum commit ID"`
	Registry      string            `yaml:"registry" default:"nvcr.io/0494871591892252/devtech-core" helptext:"Destination registry and namespace; the target Docker daemon must already have push credentials"`
}
