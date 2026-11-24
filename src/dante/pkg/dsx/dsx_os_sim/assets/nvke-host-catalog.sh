#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# With the host container and csc_host_image nvke, deploy-dsx-site runs this script on the host itself before the
# container stages. It gets the NVKE catalog artifacts (site/nvke/build-nvke.sh) into the catalog under work_dir:
# pulled from the registry, or built here and pushed when publishing is on. NVKE's package build needs podman 4 or
# later and an awk with interval expressions; the host container is Ubuntu 22.04 (podman 3, mawk), the host is not.
# work_dir is the same path in the container, so dsx-site.sh's nvke_get finds each artifact and does not build it.
# Inputs: the dsx-site environment (DSX_SITE_WORK_DIR, the registry and NVKE settings).
set -Eeuo pipefail

readonly TYPE_NAME=dsx-site
readonly WORK_DIR=${DSX_SITE_WORK_DIR:-/var/lib/dsx-site}
readonly CATALOG="$WORK_DIR/$TYPE_NAME/catalog"

log() { printf '[%s] %s\n' "$TYPE_NAME" "$*" >&2; }
fail() { log "ERROR: $*"; exit 1; }

# shellcheck source=catalog.sh
source "$(dirname "${BASH_SOURCE[0]}")/catalog.sh"
# shellcheck source=site/nvke/build-nvke.sh
source "$(dirname "${BASH_SOURCE[0]}")/site/nvke/build-nvke.sh"

nvke_host_podman_ok() {
  local version major
  version=$(podman version --format '{{.Client.Version}}' 2>/dev/null) || version=""
  major=${version%%.*}
  [[ $major =~ ^[0-9]+$ ]] && ((major >= 4))
}

nvke_host_awk_ok() { echo aa | awk '/^a{2}$/ { found = 1 } END { exit !found }'; }

# nvke_host_tools: podman 4 or later and GNU awk, from the host's apt sources when missing.
nvke_host_tools() {
  local -a missing=()
  nvke_host_podman_ok || missing+=(podman)
  nvke_host_awk_ok || missing+=(gawk)
  ((${#missing[@]} == 0)) && return 0
  DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l apt-get install -y -q --no-install-recommends "${missing[@]}" >&2 || true
  nvke_host_podman_ok || fail "the NVKE builds need podman 4 or later on the host (found $(podman version --format '{{.Client.Version}}' 2>/dev/null || echo none))"
  nvke_host_awk_ok || fail "the NVKE builds need an awk with interval expressions (GNU awk) on the host"
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
  nvke_host_tools
  for component in node nvkectl controller capiProvisioned; do
    nvke_get "$component" "$CATALOG"
    log "NVKE $component on the host: $NVKE_ARTIFACT"
  done
fi
