// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecache

// BazelPublicRegistryShellHelper isolates registry authentication for Stratum's
// public base images. An organization-scoped NVCR key can deny those pulls even
// though anonymous access succeeds. Only the Bazel subprocess receives the
// empty configuration; source checkout and image publication retain host auth.
func BazelPublicRegistryShellHelper() string {
	return `
dante_bazel_with_public_registry_auth() (
  umask 077
  dante_bazel_config="$(mktemp -d "${TMPDIR:-/tmp}/dante-bazel-auth.XXXXXX")" || return
  trap 'rm -rf "${dante_bazel_config}"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  printf '{}\n' > "${dante_bazel_config}/config.json" || return
  DOCKER_CONFIG="${dante_bazel_config}" "$@"
)
`
}
