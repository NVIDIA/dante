#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

if [[ $# != 2 ]]; then
  echo "usage: bash $0 /path/to/services /path/to/dsx-exchange" >&2
  exit 2
fi
[[ $(uname -s) == Linux && $(uname -m) == aarch64 ]] || {
  echo 'error: run on native ARM64 Linux; this example does not use emulation' >&2
  exit 1
}
services=$(cd "$1" && pwd)
exchange=$(cd "$2" && pwd)
revision=54078340389e952969b718559ef6e2e8dba12bdf
exchange_revision=e0ce1b38c831fc107700caef948c35c1debaa262
[[ $(git -C "$services" rev-parse HEAD) == "$revision" ]]
[[ $(git -C "$exchange" rev-parse HEAD) == "$exchange_revision" ]]
[[ -z $(git -C "$services" status --porcelain) ]]
[[ -z $(git -C "$exchange" status --porcelain) ]]

for service in inventory baremetal-instance-controller shard-allocation \
  compute-provisioning vpc-shard compute-api vpc settings tenant-mgmt events events-monitor; do
  image="localhost:5000/mono-$service:rc1-local"
  docker build --platform linux/arm64 \
    --build-arg "GIT_HASH=$revision" --build-arg CICD_IMAGE_TAG=v1.1.0-rc.1-local \
    -f "$services/services/$service/Dockerfile" -t "$image" "$services"
  [[ $(docker image inspect "$image" --format '{{.Architecture}}') == arm64 ]]
  docker save "$image" | microk8s ctr images import -
done

image=localhost:5000/auth-callout:2.9.0-local
docker build --platform linux/arm64 \
  --build-arg "LABEL_REVISION=$exchange_revision" --build-arg LABEL_VERSION=2.9.0-local \
  -f "$exchange/auth-callout/build/package/Dockerfile" -t "$image" "$exchange/auth-callout"
[[ $(docker image inspect "$image" --format '{{.Architecture}}') == arm64 ]]
docker save "$image" | microk8s ctr images import -
echo 'PASS: 12 ARM64 images built and imported locally; no registry push'
