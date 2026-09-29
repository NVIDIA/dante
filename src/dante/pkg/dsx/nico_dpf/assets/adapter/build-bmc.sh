#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
bmc=$DANTE_DPF_SOURCE/library/bmc/bmc-mock
image=$("$bmc/image-reference.sh" "$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY")
# The builder verifies the source archive and applies its virtual-media and
# firmware patches. The ordinary NICo bmc-mock image lacks these behaviors.
"$bmc/build.sh" "$image"
# build.sh leaves the image in the local Docker daemon under its registry name.
# Prefer pushing with the daemon itself: distro skopeo builds (1.13 on Ubuntu
# 24.04) speak Docker API 1.41 to the docker-daemon transport, which Docker 29+
# rejects ("client version 1.41 is too old. Minimum supported API version is
# 1.44"). docker push needs the registry in the daemon's insecure-registries
# (plain HTTP); when it is not, fall back to the skopeo copy.
if ! docker push "$image"; then
  echo "docker push of $image failed; falling back to skopeo copy from the docker daemon" >&2
  auth=$(mktemp "$DANTE_DPF_RUNTIME/bmc-auth.XXXXXX")
  trap 'rm -f -- "$auth"' EXIT
  printf '%s\n' '{"auths":{}}' >"$auth"
  skopeo copy --dest-tls-verify=false --authfile "$auth" \
    "docker-daemon:$image" "docker://$image"
fi
