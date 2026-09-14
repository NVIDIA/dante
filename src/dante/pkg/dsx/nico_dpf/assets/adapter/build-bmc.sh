#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
bmc=$DANTE_DPF_SOURCE/library/bmc/bmc-mock
image=$("$bmc/image-reference.sh" "$DANTE_DPF_REGISTRY/$DANTE_DPF_REPOSITORY")
# The reference verifies the source archive and applies its virtual-media and
# firmware patches. The ordinary NICo bmc-mock image lacks these behaviors.
"$bmc/build.sh" "$image"
auth=$(mktemp "$DANTE_DPF_RUNTIME/bmc-auth.XXXXXX")
trap 'rm -f -- "$auth"' EXIT
printf '%s\n' '{"auths":{}}' >"$auth"
skopeo copy --dest-tls-verify=false --authfile "$auth" \
  "docker-daemon:$image" "docker://$image"
