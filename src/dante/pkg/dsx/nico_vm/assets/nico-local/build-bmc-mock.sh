#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
[ "$#" -le 1 ] || { echo "usage: $0 [source-directory]" >&2; exit 2; }
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
. "$script_dir/bmc-mock/source.env"
source_dir=${NICO_BMC_SOURCE_PATH:-${1:-}}
repository=${NICO_BMC_SOURCE_REPOSITORY:-$BMC_SOURCE_REPOSITORY}
revision=${NICO_BMC_SOURCE_REVISION:-}
if [ -n "$source_dir" ] && [ -n "${NICO_BMC_SOURCE_REPOSITORY:-}" ]; then
  echo "bmc.source_path and bmc.repository are mutually exclusive" >&2; exit 2
fi
if [ -n "${NICO_BMC_SOURCE_REPOSITORY:-}" ] && [ -z "$revision" ]; then
  echo "bmc.repository requires bmc.revision" >&2; exit 2
fi
if [ -z "$source_dir" ]; then revision=${revision:-$BMC_SOURCE_REVISION}; fi
if [ -n "$revision" ]; then
  case "$revision" in *[!0-9a-f]*) echo "bmc.revision must be a full lowercase source commit" >&2; exit 2;; esac
  [ "${#revision}" -eq 40 ] || { echo "bmc.revision must be a full lowercase source commit" >&2; exit 2; }
fi
case "$repository" in -*|*' '*|*'
'*|*'	'*) echo "invalid BMC repository" >&2; exit 2;; esac
registry=${NICO_LOCAL_REGISTRY:-localhost:5000/nico}
tag=${NICO_LOCAL_BMC_TAG:-nico-local}
image=$registry/bmc-mock:$tag
platform=${NICO_BMC_PLATFORM:-linux/amd64}
case "$platform" in linux/amd64|linux/arm64) ;; *) echo "unsupported BMC platform: $platform" >&2; exit 2;; esac
output=${NICO_BMC_OUTPUT:-push}
case "$output" in push|load) ;; *) echo "unsupported BMC output: $output" >&2; exit 2;; esac
runtime_patch=$script_dir/bmc-mock/vmctl-bmc-runtime.patch
patch_checksum=$(sha256sum "$runtime_patch")
patch_digest=${patch_checksum%% *}
case "$patch_digest" in *[!0-9a-f]*) echo 'Invalid BMC runtime patch digest' >&2; exit 1;; esac
[ "${#patch_digest}" -eq 64 ] || { echo 'Invalid BMC runtime patch digest' >&2; exit 1; }
# Explicit local source overrides must not be hidden by a published cache hit.
use_cache=false
if [ -n "${DANTE_NICO_IMAGE_CACHE_SCRIPT:-}" ] && [ -z "${NICO_BMC_SOURCE_PATH:-}" ] && \
   { [ "$platform" = linux/amd64 ] || [ "${NICO_SUPPORT_IMAGES_ONLY:-false}" = true ]; } && [ "$output" = push ]; then
  . "$DANTE_NICO_IMAGE_CACHE_SCRIPT"
  use_cache=true
  if dante_vm_cache_pull nico-vm-bmc-mock "$platform" "$image" false; then
    expected_identity="${revision:-$BMC_SOURCE_REVISION} $patch_digest"
    identity=$(docker image inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}} {{index .Config.Labels "io.dante.bmc.runtime-patch.sha256"}}' "$image")
    if [ "$identity" != "$expected_identity" ]; then
      printf 'BMC image %s has source/patch identity %s; expected %s\n' "$image" "$identity" "$expected_identity" >&2
      exit 1
    fi
    docker push "$image"
    exit 0
  else
    cache_status=$?
    [ "$cache_status" -eq 3 ] || exit "$cache_status"
  fi
fi
for command_name in docker patch tar; do
  command -v "$command_name" >/dev/null 2>&1 || { echo "required bmc-mock build command is unavailable: $command_name" >&2; exit 1; }
done
work_dir=$(mktemp -d "${TMPDIR:-/tmp}/dante-nico-bmc-build.XXXXXX")
trap 'rm -rf -- "$work_dir"' EXIT HUP INT TERM
patched_source=$work_dir/infra-controller
install -d -m 0755 "$patched_source"
if [ -n "$source_dir" ]; then
  source_dir=$(CDPATH= cd -- "$source_dir" && pwd)
  if [ -n "$revision" ]; then
    resolved=$(git -C "$source_dir" rev-parse --verify "$revision^{commit}")
    [ "$resolved" = "$revision" ] || { echo "BMC source commit mismatch" >&2; exit 1; }
    git -C "$source_dir" archive --format=tar "$revision" >"$work_dir/source.tar"
  else
    # Explicit local sources may include uncommitted work; never modify them.
    (cd "$source_dir" && tar --exclude=.git --exclude=target --exclude='target-*' -cf "$work_dir/source.tar" .)
    revision=local-source
  fi
  tar -xf "$work_dir/source.tar" -C "$patched_source"
else
  git init --quiet "$patched_source"
  git -C "$patched_source" fetch --depth=1 -- "$repository" "$revision"
  resolved=$(git -C "$patched_source" rev-parse --verify FETCH_HEAD^{commit})
  [ "$resolved" = "$revision" ] || { echo "BMC source commit mismatch" >&2; exit 1; }
  git -C "$patched_source" checkout --quiet --detach "$revision"
fi
[ -f "$patched_source/crates/bmc-mock/Dockerfile" ] || { echo "BMC source is missing crates/bmc-mock/Dockerfile" >&2; exit 1; }
if patch --dry-run --forward --batch --fuzz=0 --directory "$patched_source" -p1 <"$runtime_patch" >/dev/null 2>&1; then
  patch --forward --batch --fuzz=0 --directory "$patched_source" -p1 <"$runtime_patch"
elif patch --dry-run --reverse --forward --batch --fuzz=0 --directory "$patched_source" -p1 <"$runtime_patch" >/dev/null 2>&1; then
  echo "bmc-mock uses the verified vmctl power/reset implementation"
else
  echo "bmc-mock source is incompatible with the shared vmctl runtime patch; port and validate the patch before building this revision" >&2
  exit 1
fi
docker buildx build --platform "$platform" "--$output" \
  --build-arg VERSION=nico-local --build-arg "CI_COMMIT_SHORT_SHA=$revision" \
  --label "org.opencontainers.image.revision=$revision" \
  --label "io.dante.bmc.runtime-patch.sha256=$patch_digest" \
  --file "$patched_source/crates/bmc-mock/Dockerfile" --tag "$image" "$patched_source"
printf '%s\n' "$image"

if [ "$use_cache" = true ]; then
  dante_vm_cache_publish nico-vm-bmc-mock "$image" true
fi
