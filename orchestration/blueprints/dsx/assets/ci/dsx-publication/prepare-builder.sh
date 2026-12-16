#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Each shared runner is an isolated native worker. Images cross jobs through
# NGC; no inbound connectivity or persistent host registration is required.

prepare_vm_binary() {
  local source_dir=${1:?Publisher source directory is required}
  local run_dir=${2:?Run directory is required}
  local architecture binary
  case "$(uname -s)/$(uname -m)" in
    Linux/aarch64|Linux/arm64) architecture=arm64 ;;
    Linux/x86_64|Linux/amd64) architecture=amd64 ;;
    *) echo 'The publication helper requires a Linux ARM64 or AMD64 host.' >&2; return 1 ;;
  esac
  binary=$run_dir/bin/vm
  mkdir -p "$run_dir/bin" || return $?
  # The source-built publisher does not contain Dockerfile.dante's tools bundle.
  # Build the matching host CLI so optional DPF PXE helpers can reuse artifacts.
  (
    bash "$source_dir/ci/vmctl-artifacts/fetch-release.sh" "$run_dir/vmctl" || exit 1
    cd "$run_dir/vmctl" || exit 1
    GOWORK=off GOTOOLCHAIN=go1.26.10 CGO_ENABLED=1 GOOS=linux GOARCH="$architecture" \
      go build -mod=readonly -trimpath -buildvcs=false -o "$binary" ./cmd/vm
  ) || return $?
  export VM_BIN="$binary"
}

prepare_builder() {
  local run_dir=${1:?Run directory is required}
  local builder=${2:?Builder name is required}
  local architecture=${3:?Native architecture is required}
  local machine
  case "$architecture" in arm64) machine=aarch64 ;; amd64) machine=x86_64 ;; *) return 2 ;; esac
  [[ $(uname -s) == Linux && $(uname -m) == "$machine" ]] || {
    echo "This job requires a native Linux $architecture runner." >&2; return 1;
  }
  docker info >/dev/null
  # Check real filesystems rather than assuming the configured disk is empty.
  python3 - "$run_dir" "$(docker info --format '{{.DockerRootDir}}')" <<'PY'
import os, sys
minimum = int(os.environ.get("DSX_MIN_FREE_GIB", "150"))
if minimum < 150:
    raise SystemExit("Publication free-space requirement cannot be less than 150 GiB")
for path in sys.argv[1:]:
    usage = os.statvfs(path if os.access(path, os.R_OK) else os.path.dirname(path))
    gib = usage.f_bavail * usage.f_frsize // 2**30
    print(f"Free space at {path}: {gib} GiB")
    if gib < minimum:
        raise SystemExit(f"Image publication needs at least {minimum} GiB free on both workspace and Docker filesystems.")
PY
  # Retain the fleet's Docker Hub mirror and other operator BuildKit settings.
  if [[ -r /etc/buildkit/buildkitd.toml ]]; then
    cat /etc/buildkit/buildkitd.toml > "$run_dir/auth/buildkitd.toml"
  else
    : > "$run_dir/auth/buildkitd.toml"
  fi
  cat >> "$run_dir/auth/buildkitd.toml" <<'TOML'

[registry."127.0.0.1:5000"]
  http = true
  insecure = true
TOML
  # Source recipes also use plain `docker build` followed by `docker tag`,
  # `docker run` or `docker push`. Keep those outputs in the daemon; an explicit
  # registry/local exporter on a build still takes precedence over this default.
  docker buildx create --name "$builder" --node "${builder}-${architecture}" \
    --driver docker-container --driver-opt network=host --driver-opt default-load=true \
    --buildkitd-config "$run_dir/auth/buildkitd.toml" \
    unix:///var/run/docker.sock
  # shellcheck disable=SC2034
  builder_created=true
  # Binfmt remains available for COPY/package-install steps. Heavy amd64 Rust
  # compilation is supplied by the native job and intercepted by our adapter.
  export BUILDX_BUILDER="$builder"
  # Native workers publish single manifests; finalization owns the verified OCI index.
  export BUILDX_NO_DEFAULT_ATTESTATIONS=1
  docker buildx inspect --bootstrap "$builder"
  docker buildx inspect --bootstrap default
}
