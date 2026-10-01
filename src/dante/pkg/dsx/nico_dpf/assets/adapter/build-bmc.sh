#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
bmc=$DANTE_DPF_SOURCE/library/bmc/bmc-mock
image=$("$bmc/image-reference.sh" "$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY")
source "$DANTE_DPF_SOURCE/dante/image-cache.sh"
case $(uname -m) in aarch64|arm64) platform=linux/arm64 ;; x86_64|amd64) platform=linux/amd64 ;; *) exit 1 ;; esac
if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} ]]; then
  if dante_pull_cached_image "$DANTE_DPF_BMC_CACHE_IMAGE" "$platform" "$image"; then
    docker push "$image"
    exit 0
  else
    status=$?
    [[ $status == 3 ]] || exit "$status"
  fi
fi
# The builder verifies the source archive and applies its virtual-media and
# firmware patches. The ordinary NICo bmc-mock image lacks these behaviors.
"$bmc/build.sh" "$image"
docker pull --platform "$platform" "$image"
auth=$(mktemp "$DANTE_DPF_RUNTIME/bmc-auth.XXXXXX")
trap 'rm -f -- "$auth"' EXIT
printf '%s\n' '{"auths":{}}' >"$auth"
skopeo copy --dest-tls-verify=false --authfile "$auth" \
  "docker-daemon:$image" "docker://$image"

if [[ -n ${DANTE_DPF_BMC_CACHE_IMAGE:-} ]]; then
  docker pull --platform "$platform" "$image"
  dante_publish_cached_image "$image" "$DANTE_DPF_BMC_CACHE_IMAGE"
fi
