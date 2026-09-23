// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

// Options selects the source revision and publication destination for a source build.
type Options struct {
	PullSecret string `yaml:"pull_secret" helptext:"Existing Kubernetes image-pull secret in each deployment namespace; empty retains the chart's configured secrets"`
	GitRef     string `yaml:"git_ref" helptext:"Required when build_images is true: source branch, tag, or full commit ID"`
	Registry   string `yaml:"registry" default:"nvcr.io/0494871591892252/devtech-core" helptext:"Destination registry and namespace; the target Docker daemon must already have push credentials"`
	Platform   string `yaml:"platform" default:"linux/arm64" helptext:"Single Docker build platform: linux/arm64 or linux/amd64; must match the workload nodes"`
}
