#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Build the NVKE node OS image (non-FDE qcow2) from source with the NVKE repository's own recipe: Packer and QEMU/KVM
# run the Ubuntu Server installer, and the node packages (nvke-agent, spire-agent, the kubeadm distribution and the
# CNI bundles) are built on this host first. The lock pins the source commit, the Ubuntu release, the Kubernetes
# version and Packer.
#   build-nvke-os-image.sh SOURCE LOCK OUTPUT
# SOURCE is a clean checkout of the lock's commit. Runs as root on the arm64 host; dsx-site.sh's build_nvke_os_image
# installs the host tools first. Inputs (environment): DSX_SITE_GOPROXY, DSX_SITE_GO_ROOT (a Go toolchain; the NVKE
# build selects its own Go release through it).
set -Eeuo pipefail

readonly source=${1:?usage: build-nvke-os-image.sh SOURCE LOCK OUTPUT}
readonly lock=${2:?usage: build-nvke-os-image.sh SOURCE LOCK OUTPUT}
readonly output=${3:?usage: build-nvke-os-image.sh SOURCE LOCK OUTPUT}
readonly arch=arm64
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
readonly script_dir
readonly go_root=${DSX_SITE_GO_ROOT:?DSX_SITE_GO_ROOT is required}

log() { printf '[nvke-os-image] %s\n' "$*" >&2; }
fail() { log "ERROR: $*"; exit 1; }

field() { python3 "$script_dir/nvke-lock.py" "$lock" "$arch" field "$1"; }

[[ $(uname -m) == aarch64 ]] || fail "the NVKE node image is built on an arm64 host"
[[ -c /dev/kvm ]] || fail "/dev/kvm is unavailable: the image build runs the installer under KVM"
[[ -x $go_root/bin/go ]] || fail "no Go toolchain in $go_root"
python3 "$script_dir/nvke-lock.py" "$lock" "$arch" check
commit=$(field commit)
release=$(field ubuntu-release)
variant=$(field variant)
[[ $(git -C "$source" rev-parse HEAD) == "$commit" ]] || fail "$source is not at $commit"
[[ -z $(git -C "$source" status --porcelain=v1 --untracked-files=normal) ]] || fail "$source is not a clean checkout"
# The OVN image's Dockerfile uses RUN --mount, which needs Podman 4 or newer (Ubuntu 24.04).
podman_major=$(podman version --format '{{.Client.Version}}' 2>/dev/null | cut -d. -f1)
[[ $podman_major =~ ^[0-9]+$ ]] && ((podman_major >= 4)) ||
  fail "the NVKE image build needs Podman 4 or newer (found ${podman_major:-none}); build it on an Ubuntu 24.04 host, or pull the artifact from the registry"

# Beside the checkout, on the work disk: the Go caches and Packer's scratch are gigabytes, and a container host's root
# file system can be small.
work=$(mktemp -d -p "$(dirname -- "$source")" .nvke-build.XXXXXX)
mkdir -m 0700 "$work/home"
# TMPDIR must be a short path: the NVKE package builds verify signatures with gpg in a mktemp home, and gpg-agent's
# socket path there must fit a Unix socket address (108 bytes). /var/tmp is on the work disk of a container host too.
tmp=$(mktemp -d -p /var/tmp nvke.XXXXXX)
trap 'rm -rf -- "$work" "$tmp"' EXIT
# Packer, pinned by the lock.
curl --fail --silent --show-error --location --retry 3 --output "$work/packer.zip" "$(field packer-url)"
printf '%s  %s\n' "$(field packer-sha256)" "$work/packer.zip" | sha256sum --check --status || fail "Packer checksum mismatch"
unzip -q -o "$work/packer.zip" packer -d "$work/bin"
chmod 0755 "$work/bin/packer"
[[ $("$work/bin/packer" version | head -n 1) == "Packer v$(field packer-version)" ]] || fail "unexpected Packer version"

# Podman runs the OVN image build. Its default seccomp profile can predate syscalls that the build's newer userland
# uses (fchmodat2), so the build containers run without a seccomp filter, as the InfraSim build does.
printf '[containers]\nseccomp_profile = "unconfined"\n' >"$work/containers.conf"
# The NVKE recipes name Docker Hub images by short names (golang@sha256:..., as Docker does). The build's own
# registries configuration resolves short names on Docker Hub; the host's configuration is left alone.
printf 'unqualified-search-registries = ["docker.io"]\nshort-name-mode = "permissive"\n' >"$work/registries.conf"

log "building the NVKE node OS image from $commit (Ubuntu $release, $variant); this takes a while"
env \
  PATH="$work/bin:$go_root/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin" \
  HOME="$work/home" \
  GOPATH="$work/go" \
  GOMODCACHE="$work/go/pkg/mod" \
  GOCACHE="$work/go-cache" \
  GOPROXY="${DSX_SITE_GOPROXY:-https://proxy.golang.org}" \
  CHECKPOINT_DISABLE=1 \
  TMPDIR="$tmp" \
  CONTAINERS_CONF="$work/containers.conf" \
  CONTAINERS_REGISTRIES_CONF="$work/registries.conf" \
  OCI_BIN=podman \
  make -C "$source/os-image/packer" "os-image-$variant" \
    ARCH="$arch" \
    UBUNTU_RELEASE="$release" \
    REQUIRE_ACCELERATION=1 \
    KVM_SETTLE_RETRIES=6 \
    NKE_PACKAGE_BUILDER=host \
    K8S_VERSIONS="$(field k8s-versions)" \
    CPUS="$(field cpus)" \
    GUEST_MEMORY_MIB="$(field guest-memory-mib)" \
    PACKER="$work/bin/packer" >&2 ||
  { tail -n 40 "$source/os-image/packer/build-logs/"*.log 2>/dev/null >&2 || true; fail "the NVKE image build failed"; }
image="$source/os-image/packer/output-$variant/nvke-node-$variant-ubuntu-$release-$arch.qcow2"
[[ -f $image && ! -L $image ]] || fail "the NVKE image build wrote no $image"
qemu-img info --output=json "$image" | python3 -c 'import json,sys; sys.exit(json.load(sys.stdin)["format"] != "qcow2")' ||
  fail "$image is not qcow2"
cp -f -- "$image" "$output.pending"
mv -f -- "$output.pending" "$output"
log "built $(basename "$image") ($(sha256sum "$output" | cut -c1-64))"
