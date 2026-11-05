#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -Eeuo pipefail

[[ $# -eq 2 ]] || {
  echo "usage: $0 DANTE_NICO_LOCAL_DIR OUTPUT_REFERENCE_FILE" >&2
  exit 2
}
readonly nico_local_dir=$(cd -- "$1" && pwd)
readonly output_reference=$2
readonly bmc_patch_dir="$nico_local_dir/bmc-mock"
# DANTE's pinned bmc-mock source (nico-local/bmc-mock/source.env); its vmctl-bmc-runtime.patch targets it.
readonly source_commit=921fe91f7826bb0947e47c9fda74578c26639e32
readonly source_sha256=25923e8c8763c384fd94f60c0361dab1beb33dbe424eb097b877fc631cc759fb
readonly source_url="${DSX_SITE_INFRA_CONTROLLER_ARCHIVE_URL:-https://github.com/NVIDIA/infra-controller/archive}/$source_commit.tar.gz"
readonly debian_mirror=${DSX_SITE_DEBIAN_URL:-http://deb.debian.org/debian}
readonly image_tag=localhost/nico/bmc-mock:dsx-site
readonly image_archive="$output_reference.oci.tar"
# A publisher build may supply the pinned archive (`git archive | gzip -n` reproduces it); the pin still applies.
readonly source_archive_input=${DSX_BMC_SOURCE_ARCHIVE:-}
readonly script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly host_arch=${DSX_SITE_HOST_ARCH:-amd64}
[[ $host_arch == amd64 || $host_arch == arm64 ]] || {
  echo "unsupported BMC image architecture: $host_arch" >&2
  exit 1
}

if [[ -n $source_archive_input ]]; then
  [[ -f $source_archive_input && ! -L $source_archive_input ]] || {
    echo "BMC source archive is not a regular file: $source_archive_input" >&2
    exit 1
  }
fi

for command_name in curl patch podman sha256sum tar; do
  command -v "$command_name" >/dev/null 2>&1 || {
    echo "required BMC build command is unavailable: $command_name" >&2
    exit 1
  }
done

temporary=$(mktemp -d)
trap 'rm -rf -- "$temporary"' EXIT
archive="$temporary/infra-controller.tar.gz"
if [[ -n $source_archive_input ]]; then
  cp -- "$source_archive_input" "$archive"
else
  curl --fail --location --silent --show-error --retry 3 --output "$archive" "$source_url"
fi
printf '%s  %s\n' "$source_sha256" "$archive" | sha256sum --check --status
tar -xzf "$archive" -C "$temporary"
source_dir="$temporary/infra-controller-$source_commit"

grep -qx "BMC_SOURCE_REVISION=$source_commit" "$bmc_patch_dir/source.env" || {
  echo "DANTE's bmc-mock source pin does not match $source_commit" >&2
  exit 1
}
# DANTE's shared vmctl power/reset/media runtime patch first, then the DSX site patches.
for patch_path in \
  "$bmc_patch_dir/vmctl-bmc-runtime.patch" \
  "$script_dir/bmc-container-debian-mirror.patch" \
  "$script_dir/bmc-podman-cache-compat.patch" \
  "$script_dir/bmc-runtime-password.patch" \
  "$script_dir/manager-reset-to-defaults.patch" \
  "$script_dir/bmc-ilo-event-log.patch"; do
  if patch --dry-run --batch --fuzz=0 --directory "$source_dir" -p1 \
    <"$patch_path" >/dev/null 2>&1; then
    patch --batch --fuzz=0 --directory "$source_dir" -p1 <"$patch_path"
    continue
  fi
  if patch --dry-run --reverse --batch --fuzz=0 --directory "$source_dir" -p1 \
    <"$patch_path" >/dev/null 2>&1; then
    echo "BMC patch already present: $(basename "$patch_path")"
    continue
  fi
  echo "BMC patch is incompatible with pinned source: $(basename "$patch_path")" >&2
  exit 1
done

podman build --platform "linux/$host_arch" \
  --build-arg DEBIAN_MIRROR="$debian_mirror" \
  --build-arg VERSION="dsx-site-$source_commit" \
  --build-arg CI_COMMIT_SHORT_SHA="${source_commit:0:12}" \
  --file "$source_dir/crates/bmc-mock/Dockerfile" \
  --tag "$image_tag" \
  "$source_dir"
pending="$image_archive.pending"
rm -f -- "$pending"
podman save --format oci-archive --output "$pending" "$image_tag"
chmod 0600 "$pending"
mv -f -- "$pending" "$image_archive"
sha256sum "$image_archive" >"$image_archive.sha256"
printf '%s\n' "$image_tag" >"$output_reference"
