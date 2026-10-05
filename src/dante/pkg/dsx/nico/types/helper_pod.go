// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

// HelperPodImage selects the image and existing namespace-local credentials for
// a task's temporary validation or setup Pods. It does not change service accounts.
type HelperPodImage struct {
	Image          string `yaml:"image" helptext:"Optional helper container image reference, including tag or digest; empty preserves this task's default"`
	PullSecretName string `yaml:"pull_secret_name" helptext:"Existing image pull secret in every namespace used by this task's helper Pods; empty preserves service-account/default credential behavior"`
}
