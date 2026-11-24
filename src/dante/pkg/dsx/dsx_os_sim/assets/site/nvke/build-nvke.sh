# shellcheck shell=bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# NVKE artifacts for dsx-site's catalog (catalog.sh), built from the public NVKE source
# (github.com/dsx-ai-factory/nvke) and public upstreams only. Each component builds from its own commit in
# nvke-arm64.lock.json, or from DSX_SITE_NVKE_<COMPONENT>_REF:
#
#   catalog name            component        artifact
#   vmctl-image-nvke-node   node             tar of image.tar.gz (vm.image/v1, nvke/node-arm64), the image's
#                                            ssh_host_ed25519_key.pub and provenance.json: nvke's own Packer build of
#                                            os-image/ (it builds the NVKE packages), then vmctl's guest contract
#   nvke-nvkectl            nvkectl          the nvkectl binary for linux/arm64, from cli/
#   nvke-controller         controller       gzip'd docker-archive of localhost/nvke/nvke-controller:<tag>
#   nvke-capi-provisioned   capiProvisioned  gzip'd docker-archive of localhost/nvke/cluster-api-provider-provisioned:<tag>
#
# The catalog tag is <first 12 hex digits of the source commit>-<first 16 hex digits of the recipe digest>. The recipe
# digest covers this file, the component's other build inputs and its toolchain pins, so a recipe change gets a new tag.
#
# Inputs (environment):
#   DSX_SITE_NVKE_REPOSITORY   NVKE source repository (HTTPS); empty: the lock's repository
#   DSX_SITE_NVKE_NODE_REF, DSX_SITE_NVKE_NVKECTL_REF, DSX_SITE_NVKE_CONTROLLER_REF,
#   DSX_SITE_NVKE_CAPI_PROVISIONED_REF
#                              a tag, branch or full commit to build instead of the lock's commit
#   DSX_SITE_GOPROXY           Go module proxy (the Go toolchain, nvkectl and the node packages)
#   NVKE_CACHE_DIR             tools, installer ISO and source mirror; default $CATALOG/nvke-cache
#   NVKE_BUILD_DIR             scratch space for the builds (tens of GB); default $NVKE_CACHE_DIR/build
# Sourced by dsx-site.sh after catalog.sh: it uses log, fail and catalog_git.

NVKE_ASSETS=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)
NVKE_LOCK_FILE=${NVKE_LOCK_FILE:-$NVKE_ASSETS/nvke-arm64.lock.json}
NVKE_CACHE_DIR=${NVKE_CACHE_DIR:-${CATALOG:-/var/lib/dsx-site/dsx-site/catalog}/nvke-cache}
NVKE_BUILD_DIR=${NVKE_BUILD_DIR:-$NVKE_CACHE_DIR/build}
NVKE_GOPROXY=${DSX_SITE_GOPROXY:-https://proxy.golang.org}

# nvke_lock KEY: a value of the lock by its dotted path.
nvke_lock() {
  python3 - "$NVKE_LOCK_FILE" "$1" <<'PY'
import json, sys
data = json.load(open(sys.argv[1], encoding="utf-8"))
if data.get("schema") != "dsx-site-nvke/v1" or data.get("architecture") != "arm64":
    raise SystemExit("NVKE lock schema or architecture mismatch")
value = data
for key in sys.argv[2].split("."):
    value = value[key]
print(value)
PY
}

nvke_component_var() {
  case $1 in
    node) echo DSX_SITE_NVKE_NODE_REF ;;
    nvkectl) echo DSX_SITE_NVKE_NVKECTL_REF ;;
    controller) echo DSX_SITE_NVKE_CONTROLLER_REF ;;
    capiProvisioned) echo DSX_SITE_NVKE_CAPI_PROVISIONED_REF ;;
    *) fail "unknown NVKE component: $1" ;;
  esac
}

nvke_repository() {
  local repository=${DSX_SITE_NVKE_REPOSITORY:-}
  [[ -n $repository ]] || repository=$(nvke_lock repository)
  [[ $repository == https://* ]] || fail "the NVKE repository must be an HTTPS URL: $repository"
  printf '%s' "$repository"
}

# nvke_commit COMPONENT: the full commit to build. A ref override is resolved with git ls-remote (a tag's peeled
# commit, else the tag or branch); a full commit is taken as is.
nvke_commit() {
  local component=$1 var ref commit
  var=$(nvke_component_var "$component")
  ref=${!var:-}
  if [[ -z $ref ]]; then
    commit=$(nvke_lock "components.$component.commit")
  elif [[ $ref =~ ^[0-9a-f]{40}$ ]]; then
    commit=$ref
  else
    [[ $ref =~ ^[A-Za-z0-9][A-Za-z0-9._/-]*$ ]] || fail "invalid $var: $ref"
    commit=$(catalog_git ls-remote "$(nvke_repository)" "refs/tags/$ref" "refs/tags/$ref^{}" "refs/heads/$ref" | awk -v tag="refs/tags/$ref" '
      $2 == tag "^{}" { peeled = $1 } $2 == tag { tagged = $1 } $2 ~ "^refs/heads/" { head = $1 }
      END { if (peeled) print peeled; else if (tagged) print tagged; else print head }')
  fi
  [[ $commit =~ ^[0-9a-f]{40}$ ]] || fail "could not resolve the NVKE $component source (${ref:-lock})"
  printf '%s' "$commit"
}

# nvke_recipe_digest COMPONENT: a digest of every build input besides the source commit. Paths are relative.
nvke_recipe_digest() {
  local component=$1 file label
  local -a values files
  values=("schema=dsx-site-nvke-artifact/v1" "component=$component" "arch=arm64")
  files=("$NVKE_ASSETS/build-nvke.sh")
  case $component in
    node)
      values+=("go=$(nvke_lock toolchain.go.version):$(nvke_lock toolchain.go.sha256)"
        "packer=$(nvke_lock toolchain.packer.version):$(nvke_lock toolchain.packer.sha256)"
        "packer-qemu=$(nvke_lock toolchain.packerQemuPlugin.version):$(nvke_lock toolchain.packerQemuPlugin.sha256)")
      local key
      for key in ubuntuRelease kubernetesVersions buildCpus buildMemoryMiB diskGiB vmctlTag cpus memoryMiB; do
        values+=("$key=$(nvke_lock "nodeImage.$key")")
      done
      files+=("$NVKE_ASSETS/adapt-nvke-node-image.py" "$NVKE_ASSETS/nvke-node-first-boot.sh"
        "$NVKE_ASSETS/../vm-nico-node-bootstrap.service" "$NVKE_ASSETS/../create-vmctl-image-artifact.py")
      ;;
    nvkectl) values+=("go=$(nvke_lock toolchain.go.version):$(nvke_lock toolchain.go.sha256)") ;;
    controller | capiProvisioned) ;;
    *) fail "unknown NVKE component: $component" ;;
  esac
  {
    printf '%s\n' "${values[@]}"
    for file in "${files[@]}"; do
      [[ -f $file ]] || fail "missing build input for NVKE $component: $file"
      label=$(realpath --relative-to="$NVKE_ASSETS/.." "$file")
      printf '%s %s\n' "$label" "$(sha256sum <"$file" | cut -c1-64)"
    done
  } | sha256sum | cut -c1-64
}

# nvke_tag COMPONENT [COMMIT]: the catalog tag.
nvke_tag() {
  local commit=${2:-}
  [[ -n $commit ]] || commit=$(nvke_commit "$1")
  printf '%s-%s' "${commit:0:12}" "$(nvke_recipe_digest "$1" | cut -c1-16)"
}

# nvke_source COMMIT DEST: a clean checkout of COMMIT, with tags (the builds stamp versions with git describe), from a
# bare mirror kept in the cache.
nvke_source() {
  local commit=$1 dest=$2 repository mirror
  repository=$(nvke_repository)
  mirror="$NVKE_CACHE_DIR/source-$(printf '%s' "$repository" | sha256sum | cut -c1-12).git"
  install -d -m 0755 "$NVKE_CACHE_DIR"
  # Concurrent builds share the mirror: one updates it at a time.
  (
    flock 9
    if [[ ! -d $mirror ]]; then
      rm -rf -- "$mirror.pending"
      catalog_git clone --quiet --bare "$repository" "$mirror.pending" >&2 || exit 1
      mv -- "$mirror.pending" "$mirror"
    fi
    if ! git -C "$mirror" cat-file -e "$commit^{commit}" 2>/dev/null; then
      catalog_git -C "$mirror" fetch --quiet --tags --force "$repository" '+refs/heads/*:refs/heads/*' >&2 || exit 1
      git -C "$mirror" cat-file -e "$commit^{commit}" 2>/dev/null ||
        catalog_git -C "$mirror" fetch --quiet "$repository" "$commit" >&2 || exit 1
    fi
  ) 9>"$mirror.lock" || return 1
  rm -rf -- "$dest"
  git clone --quiet --no-checkout "$mirror" "$dest" >&2 &&
    git -C "$dest" checkout --quiet --detach "$commit" >&2 || return 1
  [[ $(git -C "$dest" rev-parse HEAD) == "$commit" && -z $(git -C "$dest" status --porcelain) ]] ||
    { log "NVKE checkout of $commit is not clean"; return 1; }
}

# nvke_go: installs the lock's Go toolchain (golang.org/toolchain through the Go proxy, checksum-pinned) in the cache
# and prints its GOROOT.
nvke_go() {
  local version sha root work
  version=$(nvke_lock toolchain.go.version)
  sha=$(nvke_lock toolchain.go.sha256)
  root="$NVKE_CACHE_DIR/go$version"
  install -d -m 0755 "$NVKE_CACHE_DIR"
  exec 8>"$root.lock"
  flock 8
  if [[ ! -x $root/bin/go ]]; then
    work=$(mktemp -d -p "$NVKE_CACHE_DIR" .go.XXXXXX)
    curl --fail --location --show-error --silent --retry 3 --output "$work/go.zip" \
      "$NVKE_GOPROXY/golang.org/toolchain/@v/v0.0.1-go$version.linux-arm64.zip" >&2 &&
      printf '%s  %s\n' "$sha" "$work/go.zip" | sha256sum --check --status &&
      python3 -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[2])' "$work/go.zip" "$work/x" ||
      { rm -rf -- "$work"; exec 8>&-; log "the Go $version toolchain download failed or did not match its checksum"; return 1; }
    chmod -R u+w,a+rX "$work/x"
    find "$work/x/golang.org/toolchain@v0.0.1-go$version.linux-arm64/bin" \
      "$work/x/golang.org/toolchain@v0.0.1-go$version.linux-arm64/pkg/tool" -type f -exec chmod 0755 {} +
    rm -rf -- "$root"
    mv -- "$work/x/golang.org/toolchain@v0.0.1-go$version.linux-arm64" "$root"
    rm -rf -- "$work"
  fi
  exec 8>&-
  printf '%s' "$root"
}

# nvke_go_env GOROOT: the environment of every Go build here: the pinned toolchain only, and modules through the
# configured proxy, verified against the public checksum database.
nvke_go_env() {
  printf '%s\n' "GOROOT=$1" "GOTOOLCHAIN=local" "GOPROXY=$NVKE_GOPROXY" "GOSUMDB=sum.golang.org" \
    "GOFLAGS=-modcacherw" "GOPATH=$NVKE_CACHE_DIR/gopath" "GOCACHE=$NVKE_CACHE_DIR/gocache" \
    "PATH=$1/bin:$NVKE_CACHE_DIR/gopath/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
}

# nvke_packer: installs the lock's Packer and its QEMU plugin (releases.hashicorp.com, checksum-pinned) and prints the
# Packer binary. The plugin is installed from its release archive, so `packer init` finds it without the GitHub API.
nvke_packer() {
  local version sha plugin_version plugin_sha root work
  version=$(nvke_lock toolchain.packer.version)
  sha=$(nvke_lock toolchain.packer.sha256)
  plugin_version=$(nvke_lock toolchain.packerQemuPlugin.version)
  plugin_sha=$(nvke_lock toolchain.packerQemuPlugin.sha256)
  root="$NVKE_CACHE_DIR/packer-$version"
  install -d -m 0755 "$NVKE_CACHE_DIR"
  exec 8>"$root.lock"
  flock 8
  if [[ ! -x $root/packer || ! -f $root/.qemu-$plugin_version ]]; then
    work=$(mktemp -d -p "$NVKE_CACHE_DIR" .packer.XXXXXX)
    curl --fail --location --show-error --silent --retry 3 --output "$work/packer.zip" \
      "https://releases.hashicorp.com/packer/$version/packer_${version}_linux_arm64.zip" >&2 &&
      printf '%s  %s\n' "$sha" "$work/packer.zip" | sha256sum --check --status &&
      curl --fail --location --show-error --silent --retry 3 --output "$work/qemu.zip" \
        "https://releases.hashicorp.com/packer-plugin-qemu/$plugin_version/packer-plugin-qemu_${plugin_version}_linux_arm64.zip" >&2 &&
      printf '%s  %s\n' "$plugin_sha" "$work/qemu.zip" | sha256sum --check --status &&
      python3 -c 'import sys, zipfile; zipfile.ZipFile(sys.argv[1]).extractall(sys.argv[3]); zipfile.ZipFile(sys.argv[2]).extractall(sys.argv[3])' \
        "$work/packer.zip" "$work/qemu.zip" "$work/x" ||
      { rm -rf -- "$work"; exec 8>&-; log "the Packer download failed or did not match its checksum"; return 1; }
    chmod 0755 "$work/x/packer" "$work/x"/packer-plugin-qemu_*
    rm -rf -- "$root"
    install -d -m 0755 "$root/plugins"
    mv -- "$work/x/packer" "$root/packer"
    CHECKPOINT_DISABLE=1 PACKER_PLUGIN_PATH="$root/plugins" "$root/packer" plugins install \
      --path "$(ls "$work/x"/packer-plugin-qemu_*)" github.com/hashicorp/qemu >&2 ||
      { rm -rf -- "$work"; exec 8>&-; return 1; }
    touch "$root/.qemu-$plugin_version"
    rm -rf -- "$work"
  fi
  exec 8>&-
  printf '%s' "$root/packer"
}

# The host packages the builds need, from the host's own apt sources.
nvke_build_packages() {
  local -a packages=(git make gcc libc6-dev unzip xorriso p7zip-full cloud-image-utils qemu-system-arm qemu-utils
    qemu-efi-aarch64 podman openssh-client python3)
  local missing=() package
  for package in "${packages[@]}"; do
    dpkg-query -W -f='${Status}' "$package" 2>/dev/null | grep -q 'install ok installed' || missing+=("$package")
  done
  ((${#missing[@]} == 0)) && return 0
  DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l apt-get install -y -q --no-install-recommends "${missing[@]}" >&2
}

# nvke_registries_conf: a podman registries.conf for the node build. The upstream OVN Dockerfile that the node packages
# build names its base image by a short name (golang@sha256:...), which Docker resolves on Docker Hub and podman only
# with a search registry; this gives podman Docker's rule. Prints the file.
nvke_registries_conf() {
  local conf="$NVKE_CACHE_DIR/registries.conf"
  install -d -m 0755 "$NVKE_CACHE_DIR"
  printf 'unqualified-search-registries = ["docker.io"]\nshort-name-mode = "permissive"\n' >"$conf.pending"
  mv -f -- "$conf.pending" "$conf"
  printf '%s' "$conf"
}

nvke_workdir() {
  install -d -m 0755 "$NVKE_BUILD_DIR"
  mktemp -d -p "$NVKE_BUILD_DIR" "$1.XXXXXX"
}

# nvke_save_image IMAGE OUTPUT: a gzip'd docker-archive of one linux/arm64 image (a single manifest, not an index:
# nvkectl and kind load it as it is).
nvke_save_image() {
  local image=$1 output=$2 platform
  platform=$(podman image inspect --format '{{.Os}}/{{.Architecture}}' "$image") || return 1
  [[ $platform == linux/arm64 ]] || { log "$image is $platform, not linux/arm64"; return 1; }
  podman save --quiet --format docker-archive --output "$output.tar" "$image" &&
    gzip -n -c "$output.tar" >"$output.pending" || { rm -f -- "$output.tar" "$output.pending"; return 1; }
  rm -f -- "$output.tar"
  mv -f -- "$output.pending" "$output"
}

# build_nvke_nvkectl OUTPUT COMMIT: cli's own release build (build-cross: static, version-stamped and checked).
build_nvke_nvkectl() {
  local output=$1 commit=$2 work goroot
  local -a env
  nvke_build_packages || return 1
  goroot=$(nvke_go) || return 1
  mapfile -t env < <(nvke_go_env "$goroot")
  work=$(nvke_workdir nvkectl)
  nvke_source "$commit" "$work/nvke" || { rm -rf -- "$work"; return 1; }
  env "${env[@]}" make -C "$work/nvke/cli" build-cross NVKECTL_PLATFORMS=linux/arm64 LEGACY_BINARY_NAME= \
    DIST="$work/dist" >&2 || { rm -rf -- "$work"; return 1; }
  "$work/dist/nvkectl-linux-arm64" version >&2 || { rm -rf -- "$work"; return 1; }
  install -m 0755 "$work/dist/nvkectl-linux-arm64" "$output.pending"
  rm -rf -- "$work"
  mv -f -- "$output.pending" "$output"
}

# nvke_build_image OUTPUT COMMIT DOCKERFILE IMAGE MAKE_DIR TAG_PREFIX: one of nvke's images with its own Dockerfile,
# from the repository root as nvke's Makefiles build it, versioned as nvke's release builds are (git describe in the
# component's tag family). The Dockerfiles pin their base images by digest.
nvke_build_image() {
  local output=$1 commit=$2 dockerfile=$3 image=$4 prefix=$5 work version
  nvke_build_packages || return 1
  work=$(nvke_workdir "$(basename "${image%%:*}")")
  nvke_source "$commit" "$work/nvke" || { rm -rf -- "$work"; return 1; }
  version=$(git -C "$work/nvke" describe --tags --match "$prefix/v[0-9]*" 2>/dev/null) ||
    version=$(git -C "$work/nvke" describe --always)
  version=${version#"$prefix"/}
  log "building $image (NVKE ${commit:0:12}, version $version)"
  podman build --quiet --platform linux/arm64 --pull=missing -f "$work/nvke/$dockerfile" \
    --build-arg "BUILD_VERSION=$version" --build-arg "GIT_VERSION=$commit" \
    --label "org.opencontainers.image.revision=$commit" --label "org.opencontainers.image.version=$version" \
    -t "$image" "$work/nvke" >&2 || { rm -rf -- "$work"; return 1; }
  rm -rf -- "$work"
  nvke_save_image "$image" "$output"
}

# build_nvke_controller OUTPUT COMMIT TAG: controller/Dockerfile.
build_nvke_controller() {
  nvke_build_image "$1" "$2" controller/Dockerfile "localhost/nvke/nvke-controller:$3" controller
}

# build_nvke_capi_provisioned OUTPUT COMMIT TAG: cluster-api-provider-provisioned/Dockerfile.
build_nvke_capi_provisioned() {
  nvke_build_image "$1" "$2" cluster-api-provider-provisioned/Dockerfile \
    "localhost/nvke/cluster-api-provider-provisioned:$3" cluster-api-provider-provisioned
}

# build_nvke_node_image OUTPUT COMMIT: nvke's non-FDE node image (os-image/packer, which builds the NVKE packages:
# kubeadm-distro, OVN, calico, the agent and SPIRE), then adapt-nvke-node-image.py's vmctl guest contract, packed as
# dsx-site's other vmctl image artifacts are.
build_nvke_node_image() {
  local output=$1 commit=$2 work goroot packer release qcow tag
  local -a env
  nvke_build_packages || return 1
  [[ -c /dev/kvm ]] || { log "the NVKE node image build needs /dev/kvm"; return 1; }
  goroot=$(nvke_go) || return 1
  packer=$(nvke_packer) || return 1
  mapfile -t env < <(nvke_go_env "$goroot")
  release=$(nvke_lock nodeImage.ubuntuRelease)
  tag=$(nvke_lock nodeImage.vmctlTag)
  work=$(nvke_workdir node-image)
  nvke_source "$commit" "$work/nvke" || { rm -rf -- "$work"; return 1; }
  install -d -m 0755 "$NVKE_CACHE_DIR/iso-cache"
  log "building the NVKE node image (NVKE ${commit:0:12}, Ubuntu $release); log: $work/packer-build.log"
  # The installer ISO is cached across builds (it is checked against nvke's pinned digest on every use). Packer's
  # update check stays off; the package builds run on this host (no Nix) and their images build with podman, which
# resolves short base image names on Docker Hub as Docker does.
  if ! env "${env[@]}" CHECKPOINT_DISABLE=1 PACKER_PLUGIN_PATH="$(dirname "$packer")/plugins" OCI_BIN=podman \
      CONTAINERS_REGISTRIES_CONF="$(nvke_registries_conf)" \
      make -C "$work/nvke/os-image/packer" os-image-non-fde ARCH=arm64 PACKER="$packer" UBUNTU_RELEASE="$release" \
      REQUIRE_ACCELERATION=1 KVM_SETTLE_RETRIES=1 NKE_PACKAGE_BUILDER=host \
      K8S_VERSIONS="$(nvke_lock nodeImage.kubernetesVersions)" CPUS="$(nvke_lock nodeImage.buildCpus)" \
      GUEST_MEMORY_MIB="$(nvke_lock nodeImage.buildMemoryMiB)" ISO_CACHE="$NVKE_CACHE_DIR/iso-cache" \
      >"$work/packer-build.log" 2>&1; then
    tail -n 60 "$work/packer-build.log" >&2
    log "the NVKE node image build failed; the work directory $work is kept"
    return 1
  fi
  qcow="$work/nvke/os-image/packer/output-non-fde/nvke-node-non-fde-ubuntu-$release-arm64.qcow2"
  [[ -s $qcow ]] || { log "the NVKE build wrote no $qcow"; return 1; }
  log "adapting the NVKE node image to vmctl's guest contract"
  python3 "$NVKE_ASSETS/adapt-nvke-node-image.py" --source "$qcow" --work "$work/adapt" --name "$tag" \
    --first-boot "$NVKE_ASSETS/nvke-node-first-boot.sh" --bootstrap-unit "$NVKE_ASSETS/../vm-nico-node-bootstrap.service" \
    --artifact-tool "$NVKE_ASSETS/../create-vmctl-image-artifact.py" --disk-gib "$(nvke_lock nodeImage.diskGiB)" \
    --cpus "$(nvke_lock nodeImage.cpus)" --memory-mib "$(nvke_lock nodeImage.memoryMiB)" \
    --source-commit "$commit" --output "$output.pending" >&2 ||
    { log "adapting the NVKE node image failed; the work directory $work is kept"; return 1; }
  rm -rf -- "$work"
  mv -f -- "$output.pending" "$output"
}

# nvke_get COMPONENT DIR: the component's artifact from the catalog (pull, else build and push when publishing), as
# DIR/<catalog name>-<tag>. Sets NVKE_ARTIFACT to that path and NVKE_ARTIFACT_TAG to the tag.
nvke_get() {
  local component=$1 dir=$2 commit tag name builder
  commit=$(nvke_commit "$component")
  tag=$(nvke_tag "$component" "$commit")
  case $component in
    node) name=vmctl-image-nvke-node builder=build_nvke_node_image ;;
    nvkectl) name=nvke-nvkectl builder=build_nvke_nvkectl ;;
    controller) name=nvke-controller builder=build_nvke_controller ;;
    capiProvisioned) name=nvke-capi-provisioned builder=build_nvke_capi_provisioned ;;
    *) fail "unknown NVKE component: $component" ;;
  esac
  install -d -m 0755 "$dir"
  NVKE_ARTIFACT="$dir/$name-$tag"
  NVKE_ARTIFACT_TAG=$tag
  catalog_get "$name" "$tag" "$NVKE_ARTIFACT" "$builder" "$commit" "$tag"
}
