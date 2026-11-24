#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Installs the NCPDK tools on this host as NCPDK's "Install the tools" page
# describes: an NCPDK checkout at a commit, deployctl built from its own
# project, and the DSX Ansible Collection's virtual environment and pinned
# Ansible dependencies. Verifies that the checkout imports the expected
# collection commit and release before building anything. deployctl and the
# SBOM materializer image (built from the checkout's dsx-sbom Dockerfile) are
# artifact catalog entries: pulled from DSX_SITE_REGISTRY when it has them,
# built here otherwise (catalog_get, from the dsx-site catalog).
# Inputs (environment): NCPDK_DIR, NCPDK_REPOSITORY, NCPDK_REF,
# COLLECTIONS_COMMIT, COLLECTIONS_RELEASE, DEPLOYCTL_REPOSITORY,
# DEPLOYCTL_VERSION, PYTHON_VERSION, MATERIALIZER ("true" builds the image),
# optional DEPLOYCTL_IMAGE (the Dockerfile's build argument), GOPROXY_URL,
# UV_INDEX, HOST_TOOLS (JSON list of pinned downloads), NCPDK_GIT_USER/
# NCPDK_GIT_TOKEN and DEPLOYCTL_GIT_USER/DEPLOYCTL_GIT_TOKEN for private
# https:// repositories, and the catalog's DSX_SITE_REGISTRY,
# DSX_SITE_REGISTRY_AUTH_JSON (podman auth file content),
# DSX_SITE_REGISTRY_TLS_VERIFY and DSX_SITE_ARTIFACT_PUBLISH.
# The last line of output is "NCPDK_INSTALL_RESULT <json>".
set -euo pipefail

die() { echo "ncpdk-install: $*" >&2; exit 1; }
log() { echo "ncpdk-install: $*"; }
fail() { die "$@"; }  # catalog_get's error hook

D=${NCPDK_DIR:?}
[ ! -L "$D" ] || die "$D is a symbolic link; give the real directory"
# The SSH user owns dir; sudo makes it when its parent is root's.
mkdir -p "$D" 2>/dev/null || sudo -n install -d -o "$(id -u)" -g "$(id -g)" -m 0755 "$D" || die "cannot create $D"

# The record of what this task made, for destroy-ncpdk-tools: its folders under $D, the
# /usr/local/bin links it made. A folder or link is added before this task makes it, so an
# interrupted run can still be undone; a folder that exists without being in the record is
# someone else's, and the task stops.
record=$D/.dante-ncpdk-tools.json
record_add() {  # record_add KEY VALUE: adds VALUE to the record's KEY list (atomic, owner-only)
  python3 - "$record" "$1" "$2" <<'PY'
import json, os, sys
path, key, value = sys.argv[1:4]
doc = {}
if os.path.exists(path):
    with open(path) as f:
        doc = json.load(f)
doc["schema"] = "dante-ncpdk-tools/v1"
doc[key] = sorted(set(doc.get(key, [])) | {value})
fd = os.open(path + ".new", os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w") as f:
    json.dump(doc, f)
os.replace(path + ".new", path)
PY
}
recorded() {  # recorded KEY VALUE: whether the record lists VALUE under KEY
  [ -e "$record" ] && python3 -c 'import json, sys
with open(sys.argv[1]) as f: sys.exit(0 if sys.argv[3] in json.load(f).get(sys.argv[2], []) else 1)' "$record" "$1" "$2"
}
# An existing record must be this task's; every folder is checked before any is claimed.
if [ -e "$record" ] || [ -L "$record" ]; then
  [ ! -L "$record" ] || die "$record is a symbolic link"
  python3 -c 'import json, sys
with open(sys.argv[1]) as f: doc = json.load(f)
import re
ok = doc.get("schema") == "dante-ncpdk-tools/v1" and all(isinstance(doc.get(k, []), list) for k in ("folders", "links"))
ok = ok and all(isinstance(n, str) and re.fullmatch(r"[a-z0-9][a-z0-9._-]{0,63}", n) for n in doc.get("links", []))
sys.exit(0 if ok and set(doc.get("folders", [])) <= {"ncpdk", "deployctl", "catalog", "tools"} else 1)' "$record" ||
    die "$record is not a record of this task; nothing changed"
fi
for folder in ncpdk deployctl catalog tools; do
  [ ! -L "$D/$folder" ] || die "$D/$folder is a symbolic link; nothing changed"
  if [ -e "$D/$folder" ] && ! recorded folders "$folder"; then
    die "$D/$folder exists and is not in $record; it is not this task's (remove it, or choose another dir)"
  fi
done
for folder in ncpdk deployctl catalog tools; do record_add folders "$folder"; done

# Host tools: each configured download is fetched with pinned_fetch (checked
# against its SHA-256 and cached in $D/tools/.downloads), unpacked under
# $D/tools/<name> and linked as /usr/local/bin/<name>. A command the host
# already has at /usr/local/bin that this task did not link is left alone.
# $D/tools/<name>/.sha256 records what this task installed.
tool_states=$D/tools/.states
mkdir -p "$D/tools"; : >"$tool_states"
python3 - "${HOST_TOOLS:-[]}" >"$D/tools/.list" <<'PY'
import json, sys
for t in json.loads(sys.argv[1] or "[]"):
    print("\t".join([t["name"], t["url"], t["sha256"], t.get("archive") or "-", t.get("member") or "-"]))
PY
while IFS=$'\t' read -r name url sum archive member; do
  link=/usr/local/bin/$name dir=$D/tools/$name
  if [ -e "$link" ] || [ -L "$link" ]; then
    case "$(readlink "$link" || true)" in
      "$dir"/*) if [ "$(cat "$dir/.sha256" 2>/dev/null)" = "$sum" ]; then echo "$name kept" >>"$tool_states"; continue; fi ;;
      *) echo "$name present" >>"$tool_states"; log "$name: $link is the host's own; not replaced"; continue ;;
    esac
  fi
  log "host tool $name"
  download=$(pinned_fetch "$D/tools/.downloads" "$name" "$url" "$sum") || die "$name: the pinned download failed"
  rm -rf "$dir.new"; mkdir -p "$dir.new"
  case "$archive" in
    -) install -m 0755 "$download" "$dir.new/$name"; target=$name ;;
    tar) pinned_member "$download" "$member" "$dir.new/$name.bin" || die "$name: $member is not in the archive"; target=$name.bin ;;
    tree) mkdir -p "$dir.new/tree" && tar -xf "$download" -C "$dir.new/tree" && target=tree/$member ;;
  esac
  [ -f "$dir.new/$target" ] || die "$name: $member is not in the archive"
  chmod 0755 "$dir.new/$target"
  echo "$sum" >"$dir.new/.sha256"
  rm -rf "$dir"; mv "$dir.new" "$dir"
  record_add links "$name"
  sudo -n ln -sfn "$dir/$target" "$link" || die "cannot link $link"
  echo "$name linked" >>"$tool_states"
done <"$D/tools/.list"
rm -f "$D/tools/.list"

for tool in git uv python3 kubectl helm; do
  command -v "$tool" >/dev/null || die "$tool is required on the target host"
done

# Credentials for private https:// repositories reach git only through this
# askpass helper, which reads them from git's environment.
askpass_dir=$(mktemp -d); trap 'rm -rf "$askpass_dir"' EXIT
# The catalog's registry login: a podman auth file in the same private folder.
if [ -n "${DSX_SITE_REGISTRY_AUTH_JSON:-}" ]; then
  (umask 077; printf '%s' "$DSX_SITE_REGISTRY_AUTH_JSON" >"$askpass_dir/registry-auth.json")
  export DSX_SITE_REGISTRY_AUTH=$askpass_dir/registry-auth.json
fi
unset DSX_SITE_REGISTRY_AUTH_JSON
[ -z "${DSX_SITE_REGISTRY:-}" ] || command -v podman >/dev/null || die "podman is required with an artifact registry"
mkdir -p "$D/catalog"
arch=$(uname -m)
# catalog_tag TEXT: an OCI tag (letters, digits, ".", "_", "-"; at most 128 characters).
catalog_tag() { printf '%s' "$1" | tr -c 'A-Za-z0-9_.-' '-' | cut -c1-128; }
# Docker needs root unless the SSH user is in the docker group.
dk() { if docker info >/dev/null 2>&1; then docker "$@"; else sudo -n docker "$@"; fi; }
# shellcheck disable=SC2016 # expanded by the helper at run time, not here
printf '#!/bin/sh\ncase "$1" in Username*) printf "%%s\\n" "$DANTE_GIT_USER" ;; *) printf "%%s\\n" "$DANTE_GIT_TOKEN" ;; esac\n' >"$askpass_dir/askpass"
chmod 0700 "$askpass_dir/askpass"

fetch_ref() {  # fetch_ref DIR REPOSITORY REF [USER TOKEN]: a clean checkout of REF, without other history
  local dir=$1 repo=$2 ref=$3 user=${4:-} token=${5:-}
  if [ ! -d "$dir/.git" ]; then
    git init -q "$dir"
  fi
  git -C "$dir" remote remove origin 2>/dev/null || true
  git -C "$dir" remote add origin "$repo" || die "cannot set the remote of $dir"
  [ "$(git -C "$dir" remote get-url origin)" = "$repo" ] || die "the remote of $dir is not $repo"
  if [ -n "$token" ]; then
    DANTE_GIT_USER=$user DANTE_GIT_TOKEN=$token GIT_ASKPASS=$askpass_dir/askpass GIT_TERMINAL_PROMPT=0 \
      git -C "$dir" -c credential.helper= fetch -q --depth 1 origin "$ref" || die "cannot fetch $ref from $repo"
  else
    git -C "$dir" fetch -q --depth 1 origin "$ref" || die "cannot fetch $ref from $repo"
  fi
  git -C "$dir" checkout -q --force --detach FETCH_HEAD || die "cannot check out $ref in $dir"
  git -C "$dir" clean -q -fdx -e .venv -e .galaxy -e bin || die "cannot clean $dir"
}

log "NCPDK $NCPDK_REF"
fetch_ref "$D/ncpdk" "$NCPDK_REPOSITORY" "$NCPDK_REF" "${NCPDK_GIT_USER:-}" "${NCPDK_GIT_TOKEN:-}"
ncpdk_commit=$(git -C "$D/ncpdk" rev-parse HEAD)
[ "$ncpdk_commit" = "$NCPDK_REF" ] || die "NCPDK checkout is $ncpdk_commit, not $NCPDK_REF"

collections="$D/ncpdk/dsx-ansible-collections"
[ -f "$collections/nvidia/dsx/galaxy.yml" ] || die "the NCPDK checkout has no dsx-ansible-collections/nvidia/dsx collection"
# imports.yaml records the exact upstream commit of every imported tree.
imported=$(python3 - "$D/ncpdk/imports.yaml" <<'PY'
import re, sys
entry = {}
for line in open(sys.argv[1]):
    m = re.match(r"\s*-?\s*(path|commit):\s*(\S+)", line)
    if not m:
        continue
    if m.group(1) == "path":
        entry = {"path": m.group(2)}
    elif entry.get("path") == "dsx-ansible-collections":
        print(m.group(2))
        break
PY
)
[ "$imported" = "$COLLECTIONS_COMMIT" ] || die "NCPDK imports dsx-ansible-collections $imported, not $COLLECTIONS_COMMIT"
# The commit is the pin. NCPDK's import may leave out the collection's CHANGELOG
# (galaxy.yml carries only a placeholder version); when the CHANGELOG is present
# its newest release must match too.
release_check=commit
if [ -f "$collections/CHANGELOG.md" ]; then
  release=$(sed -n -E 's/^## \[([0-9]+\.[0-9]+\.[0-9]+)\].*/\1/p' "$collections/CHANGELOG.md" | head -n 1)
  [ "$release" = "$COLLECTIONS_RELEASE" ] || die "the imported collection is release ${release:-unknown}, not $COLLECTIONS_RELEASE"
  release_check=changelog
else
  log "the import has no CHANGELOG; release $COLLECTIONS_RELEASE is taken from the pinned commit $COLLECTIONS_COMMIT"
fi

# build_deployctl OUTPUT: deployctl from its project at DEPLOYCTL_VERSION, with make build.
build_deployctl() {
  local tool go_minor
  for tool in make go; do command -v "$tool" >/dev/null || die "$tool is required to build deployctl"; done
  go_minor=$(go env GOVERSION | sed -E 's/^go1\.([0-9]+).*/\1/')
  [ "${go_minor:-0}" -ge 26 ] || die "deployctl needs Go 1.26 or later (found $(go env GOVERSION))"
  fetch_ref "$D/deployctl" "$DEPLOYCTL_REPOSITORY" "$DEPLOYCTL_VERSION" "${DEPLOYCTL_GIT_USER:-}" "${DEPLOYCTL_GIT_TOKEN:-}"
  # The builder runs in an `||` context, where set -e does not stop: each step is checked.
  rm -f -- "$D/deployctl/bin/deployctl" || die "cannot remove the previous deployctl build"
  (
    cd "$D/deployctl" || exit 1
    [ -z "${GOPROXY_URL:-}" ] || export GOPROXY="$GOPROXY_URL"
    # Build with the host's Go; never download a toolchain behind the operator's back.
    export GOTOOLCHAIN=local
    make build VERSION="$DEPLOYCTL_VERSION" >/dev/null
  ) || die "make build of deployctl failed"
  [ -x "$D/deployctl/bin/deployctl" ] || die "make build did not produce bin/deployctl"
  install -m 0755 "$D/deployctl/bin/deployctl" "$1.partial" && mv -f -- "$1.partial" "$1" || die "cannot write the deployctl artifact"
}
log "deployctl $DEPLOYCTL_VERSION"
# The tag names every input: the repository, the version and the arch.
deployctl_tag=$(catalog_tag "$DEPLOYCTL_VERSION-$(printf '%s' "$DEPLOYCTL_REPOSITORY" | sha256sum | cut -c1-12)-$arch")
catalog_get deployctl "$deployctl_tag" "$D/catalog/deployctl-$deployctl_tag" build_deployctl
deployctl="$D/deployctl/bin/deployctl"
mkdir -p "$D/deployctl/bin"
cmp -s "$D/catalog/deployctl-$deployctl_tag" "$deployctl" || install -m 0755 "$D/catalog/deployctl-$deployctl_tag" "$deployctl"
deployctl_version=$("$deployctl" --version 2>&1 | head -n 1)

# build_materializer OUTPUT: the SBOM materializer image from the checkout's dsx-sbom tree, with its own
# Dockerfile as it is, saved as an image archive. DEPLOYCTL_IMAGE, when set, is the Dockerfile's build argument.
build_materializer() {
  local args=()
  command -v docker >/dev/null || die "docker is required to build the materializer image"
  # The task runs under umask 077, so the checkout is owner-only; COPY keeps those modes, and the image's own user
  # could not run its entrypoint ("Permission denied"). The tree is the pinned build input, not a secret.
  chmod -R go+rX -- "$D/ncpdk/dsx-sbom" || die "cannot make the dsx-sbom tree readable for the image build"
  [ -z "${DEPLOYCTL_IMAGE:-}" ] || args+=(--build-arg "DEPLOYCTL_IMAGE=$DEPLOYCTL_IMAGE")
  (cd "$D/ncpdk/dsx-sbom" && dk build -q -f argocd/docker/Dockerfile ${args[@]+"${args[@]}"} -t "$materializer_image" .) >/dev/null ||
    die "the materializer image build failed"
  dk save "$materializer_image" >"$1.partial" || die "cannot save the materializer image"
  mv -f -- "$1.partial" "$1" || die "cannot write the materializer archive"
}
materializer_image="" materializer_archive=""
if [ "${MATERIALIZER:-true}" = true ]; then
  [ -f "$D/ncpdk/dsx-sbom/argocd/docker/Dockerfile" ] || die "the NCPDK checkout has no dsx-sbom/argocd/docker/Dockerfile"
  # The tag names every input: the NCPDK commit (the dsx-sbom tree), the deployctl image argument, the recipe
  # (build_materializer; bump materializer_recipe when it changes what it builds) and the arch.
  materializer_recipe=r2
  materializer_tag=$(catalog_tag "${ncpdk_commit:0:12}-$(printf '%s' "${DEPLOYCTL_IMAGE:-dockerfile-default}" | sha256sum | cut -c1-12)-$materializer_recipe-$arch")
  materializer_image=dante-ncpdk-materializer:$materializer_tag
  materializer_archive=$D/catalog/ncpdk-materializer-$materializer_tag.tar
  log "SBOM materializer $materializer_image"
  catalog_get ncpdk-materializer "$materializer_tag" "$materializer_archive" build_materializer
fi

log "DSX Ansible Collection $COLLECTIONS_RELEASE environment"
(
  cd "$collections"
  [ -z "${UV_INDEX:-}" ] || export UV_DEFAULT_INDEX="$UV_INDEX"
  # Pin the interpreter: left alone, uv takes the newest Python it finds, which
  # can be newer than the collection's ansible-core supports.
  uv sync -q --group dev --python "$PYTHON_VERSION"
  uv run -q ansible-galaxy collection install -r requirements.yml >/dev/null
)
ansible_core=$(cd "$collections" && uv run -q ansible-playbook --version | sed -n -E '1s/.*core ([0-9.]+).*/\1/p')

python_version=$("$collections/.venv/bin/python" -c 'import platform; print(platform.python_version())')
python3 - "$D" "$ncpdk_commit" "$collections" "$COLLECTIONS_RELEASE" "$COLLECTIONS_COMMIT" "$deployctl" "$deployctl_version" "$ansible_core" "$release_check" "$python_version" "$tool_states" "$materializer_image" "$materializer_archive" <<'PY'
import json, sys
d, commit, coll, release, ccommit, deployctl, dversion, core, check, pyver, states, mimage, marchive = sys.argv[1:14]
with open(states) as f:
    tools = dict(line.split() for line in f if line.strip())
print("NCPDK_INSTALL_RESULT " + json.dumps({
    "ncpdk_dir": d + "/ncpdk", "ncpdk_commit": commit, "collections_dir": coll,
    "collection_source": coll + "/nvidia/dsx",
    "blueprint": coll + "/deployctl/cluster-bootstrap/blueprint-oss-common-service.yaml",
    "collections_release": release, "collections_commit": ccommit, "release_check": check,
    "deployctl_path": deployctl, "deployctl_version": dversion, "ansible_core_version": core, "python_version": pyver,
    "host_tools": tools, "materializer_image": mimage, "materializer_archive": marchive,
}))
PY
