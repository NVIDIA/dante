#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -euo pipefail

usage() {
  cat <<'USAGE'
Usage: install-prerequisites.sh charts|images|vmctl|vm-images|worker [--runner-user USER]

Install missing publication tools on Ubuntu 24.04 (amd64 or arm64).
charts: Git, Python and pinned Helm 3.
images: charts tools, Docker/Buildx, native build tools and packaging binfmt.
vmctl: Docker, native device/QEMU build tools, both cross compilers and Packer.
vm-images: images tools plus Packer, QEMU/UEFI and native VM image build tools.
worker: Docker/Buildx and common tools for a native remote Buildx worker.

Run as the runner account with passwordless sudo, or as root with
--runner-user USER. Existing Docker installations and data are preserved.
Go and the workflow's Python environment are installed by Actions setup steps.
USAGE
}

die() { echo "ERROR: $*" >&2; return 1; }
as_root() { "${root_command[@]}" "$@"; }
download() { curl --fail --silent --show-error --location --retry 5 --proto '=https' --tlsv1.2 "$@"; }

install_packages() {
  local package
  local missing=()
  for package in "$@"; do
    if [[ "$(dpkg-query -W -f='${Status}' "$package" 2>/dev/null || true)" != 'install ok installed' ]]; then
      missing+=("$package")
    fi
  done
  if (( ${#missing[@]} )); then
    as_root env DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 \
      apt-get -o DPkg::Lock::Timeout=300 update
    as_root env DEBIAN_FRONTEND=noninteractive NEEDRESTART_SUSPEND=1 \
      apt-get -o DPkg::Lock::Timeout=300 install --yes --no-upgrade --no-install-recommends "${missing[@]}"
  fi
}

install_helm() {
  local version=3.21.4 checksum archive
  if command -v helm >/dev/null && [[ "$(helm version --template '{{.Version}}')" == "v${version}" ]]; then
    return
  fi
  case "$host_arch" in
    amd64) checksum=61f88ab166748cb19604d7884cb100ae9ccb13804ddeb98e08af167eacbb6a14 ;;
    arm64) checksum=b54c04b4e0b2540bbdc08c17a121dab70e9a2ed0de5705528fec68a5fd3b85a7 ;;
  esac
  # Official get.helm.sh release archive checksums, pinned for both architectures.
  archive="helm-v${version}-linux-${host_arch}.tar.gz"
  download "https://get.helm.sh/${archive}" -o "${download_dir}/${archive}"
  printf '%s  %s\n' "$checksum" "${download_dir}/${archive}" | sha256sum --check --strict
  tar -xzf "${download_dir}/${archive}" -C "$download_dir" "linux-${host_arch}/helm"
  as_root install -m 0755 "${download_dir}/linux-${host_arch}/helm" /usr/local/bin/helm
}

install_packer() {
  local version=1.14.1 checksum archive
  if command -v packer >/dev/null && [[ "$(packer version | head -1)" == "Packer v${version}" ]]; then
    return
  fi
  # Official release checksums from releases.hashicorp.com/packer/1.14.1/.
  case "$host_arch" in
    amd64) checksum=b9c39b150fd856c6a6ab1639acc01a181d85033f4e0dc6c9ef87bbb692a59c31 ;;
    arm64) checksum=b640f5db43ab4c4ad5060cf9144fb3a9461ef56e7fd3368fc39c66eab5a2247e ;;
  esac
  archive="packer_${version}_linux_${host_arch}.zip"
  download "https://releases.hashicorp.com/packer/${version}/${archive}" -o "${download_dir}/${archive}"
  printf '%s  %s\n' "$checksum" "${download_dir}/${archive}" | sha256sum --check --strict
  unzip -o "${download_dir}/${archive}" packer -d "$download_dir"
  as_root install -m 0755 "$download_dir/packer" /usr/local/bin/packer
}

install_buildx() {
  if docker buildx version >/dev/null 2>&1; then
    return
  fi
  # Install only a missing CLI plugin; never replace a functioning daemon.
  local version=0.36.1 checksum
  case "$host_arch" in
    amd64) checksum=48af8a397ebd60178778bf63611dbcebe5f5e7a9be90eb9147b24b9587455778 ;;
    arm64) checksum=5d0cafd9d16afe1a0f0d9529885344ace2cc99efdd531b6c783c5455a6001569 ;;
  esac
  download "https://github.com/docker/buildx/releases/download/v${version}/buildx-v${version}.linux-${host_arch}" \
    -o "${download_dir}/docker-buildx"
  printf '%s  %s\n' "$checksum" "${download_dir}/docker-buildx" | sha256sum --check --strict
  as_root install -d -m 0755 /usr/local/lib/docker/cli-plugins
  as_root install -m 0755 "${download_dir}/docker-buildx" /usr/local/lib/docker/cli-plugins/docker-buildx
}

install_docker() {
  local package
  if ! command -v docker >/dev/null; then
    # Docker CE conflicts with these packages. Do not remove an existing runtime.
    for package in docker.io docker-ce docker-ce-cli podman-docker containerd containerd.io runc; do
      if [[ "$(dpkg-query -W -f='${Status}' "$package" 2>/dev/null || true)" == 'install ok installed' ]]; then
        die "${package} is installed but docker is unavailable; repair that installation first."
        return 1
      fi
    done
    # Signed repository setup follows docs.docker.com/engine/install/ubuntu/.
    download https://download.docker.com/linux/ubuntu/gpg -o "${download_dir}/docker.asc"
    as_root install -d -m 0755 /etc/apt/keyrings
    as_root install -m 0644 "${download_dir}/docker.asc" /etc/apt/keyrings/dante-docker.asc
    cat >"${download_dir}/docker.sources" <<DOCKER_SOURCE
Types: deb
URIs: https://download.docker.com/linux/ubuntu
Suites: noble
Components: stable
Architectures: ${host_arch}
Signed-By: /etc/apt/keyrings/dante-docker.asc
DOCKER_SOURCE
    # Respect an existing source definition rather than adding conflicting keys.
    if ! grep -Rqs 'download.docker.com/linux/ubuntu' /etc/apt/sources.list /etc/apt/sources.list.d 2>/dev/null; then
      as_root install -m 0644 "${download_dir}/docker.sources" /etc/apt/sources.list.d/dante-docker.sources
    fi
    install_packages docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
    as_root systemctl enable --now docker
  fi
  install_buildx
  if ! as_root docker --host unix:///var/run/docker.sock info >/dev/null 2>&1; then
    # Starting a stopped installed daemon preserves its configuration and data.
    as_root systemctl start docker
  fi
  as_root docker --host unix:///var/run/docker.sock info >/dev/null
  as_root groupadd --force docker
  as_root usermod -aG docker "$runner_user"
  # An already-running Actions service does not inherit newly added groups.
  # Grant this account access to this socket now; the group covers new services.
  as_root setfacl -m "u:${runner_user}:rw" /var/run/docker.sock
  docker buildx version
}

install_bazelisk() {
  local version=1.29.0 checksum target
  case "$host_arch" in
    amd64) checksum=5a408715e932c0250d28bd84555f12edbf70117de42f9181691c736eacc4a992 ;;
    arm64) checksum=e20e8b0f4f240091b7a55bf17b9398bd4f40ee70ae0208dff95dd4c445fb4010 ;;
  esac
  target="/usr/local/lib/dante-publication/bazelisk-${version}"
  if [[ ! -f "$target" ]] || ! printf '%s  %s\n' "$checksum" "$target" | sha256sum --check --status; then
    download "https://github.com/bazelbuild/bazelisk/releases/download/v${version}/bazelisk-linux-${host_arch}" \
      -o "${download_dir}/bazelisk"
    printf '%s  %s\n' "$checksum" "${download_dir}/bazelisk" | sha256sum --check --strict
    as_root install -d -m 0755 /usr/local/lib/dante-publication
    as_root install -m 0755 "${download_dir}/bazelisk" "$target"
  fi
  # Publication prepends this directory to select Bazelisk for .bazelversion,
  # while leaving any operator-owned bazel executable in place.
  as_root install -d -m 0755 /usr/local/lib/dante-publication/bin
  as_root ln -sfn "$target" /usr/local/lib/dante-publication/bin/bazel
  if ! command -v bazel >/dev/null; then
    as_root ln -s "$target" /usr/local/bin/bazel
  fi
}

install_packaging_binfmt() {
  local emulator
  case "$host_arch" in
    arm64) emulator=qemu-x86_64 ;;
    amd64) emulator=qemu-aarch64 ;;
  esac
  install_packages qemu-user-static binfmt-support
  as_root update-binfmts --enable "$emulator"
  # F (fix-binary) is required for the interpreter inside build containers.
  if [[ ! -r "/proc/sys/fs/binfmt_misc/${emulator}" ]] ||
    ! grep -Eq '^flags:.*F' "/proc/sys/fs/binfmt_misc/${emulator}"; then
    die "${emulator} binfmt registration lacks fix-binary support; inspect the host's binfmt configuration."
    return 1
  fi
}

install_vmctl_tools() {
  # Cross GCC only recommends the target libc headers; install them explicitly
  # because install_packages disables recommendations and CGO needs the sysroot.
  install_packages build-essential gcc-aarch64-linux-gnu g++-aarch64-linux-gnu gcc-x86-64-linux-gnu \
    libc6-dev-arm64-cross libc6-dev-amd64-cross meson ninja-build \
    pkg-config libglib2.0-dev libpixman-1-dev zlib1g-dev libfdt-dev libslirp-dev ripgrep
  if [[ "$host_arch" == amd64 || ${mode:-} == vm-images ]]; then
    install_packages unzip qemu-utils qemu-system-x86 qemu-system-arm
    install_packer
  fi
}

main() {
  local mode=${1:-}
  case "$mode" in
    -h|--help) usage; return ;;
    charts|images|vmctl|vm-images|worker) shift ;;
    *) usage >&2; return 2 ;;
  esac
  runner_user=${SUDO_USER:-$(id -un)}
  while (( $# )); do
    case "$1" in
      --runner-user) [[ $# -ge 2 && -n "$2" ]] || { die '--runner-user requires a value'; return 2; }; runner_user=$2; shift 2 ;;
      *) die "Unknown argument: $1"; return 2 ;;
    esac
  done
  [[ "$(uname -s)" == Linux ]] || { die 'Ubuntu 24.04 Linux is required.'; return 1; }
  # shellcheck disable=SC1091
  . /etc/os-release
  [[ "$ID" == ubuntu && "$VERSION_ID" == 24.04 ]] || { die 'Ubuntu 24.04 is required.'; return 1; }
  host_arch=$(dpkg --print-architecture)
  case "$host_arch" in amd64|arm64) ;; *) die 'Only amd64 and arm64 are supported.'; return 1 ;; esac
  id "$runner_user" >/dev/null
  root_command=()
  if [[ "$(id -u)" -ne 0 ]]; then
    sudo -n true || { die 'Passwordless sudo is required to install missing prerequisites.'; return 1; }
    root_command=(sudo -n)
  fi
  if [[ "$mode" != charts ]]; then
    [[ "$(id -u "$runner_user")" -ne 0 ]] || { die 'Select a non-root --runner-user for Docker access.'; return 1; }
    [[ -z "${DOCKER_HOST:-}" || "$DOCKER_HOST" == unix:///var/run/docker.sock ]] || {
      die 'Prerequisite installation requires the local /var/run/docker.sock daemon.'; return 1;
    }
  fi
  export PATH="/usr/local/bin:${PATH}"
  download_dir=$(mktemp -d)
  trap 'rm -rf "$download_dir"' EXIT
  install_packages ca-certificates curl git bash python3 python3-yaml python3-venv jq openssh-client coreutils tar gzip xz-utils zstd
  if [[ "$mode" != worker ]]; then
    install_helm
  fi
  if [[ "$mode" != charts ]]; then
    install_packages acl
    install_docker
  fi
  if [[ "$mode" == images || "$mode" == vm-images ]]; then
    install_packages skopeo make binutils build-essential mold ripgrep pkg-config unzip rsync
    install_bazelisk
    install_packaging_binfmt
  fi
  if [[ "$mode" == vmctl || "$mode" == vm-images ]]; then
    install_vmctl_tools
  fi
  if [[ "$mode" == vm-images ]]; then
    # QEMU's virtio NIC defaults reference efi-virtio.rom even for disk boots;
    # --no-install-recommends otherwise omits the package containing that ROM.
    install_packages qemu-efi-aarch64 ipxe-qemu ovmf xorriso iproute2 util-linux openssl
  fi
  echo "Publication ${mode} prerequisites installed."
}

if [[ "${BASH_SOURCE[0]:-$0}" == "$0" ]]; then
  main "$@"
fi
