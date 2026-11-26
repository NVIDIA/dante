# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Artifact catalog for dsx-site: pull an artifact from the configured OCI repository, or build it when the
# repository confirms that it is missing, then push the build when publishing is on.
#
# An artifact is one file in a one-layer OCI image at /artifact, tagged from its inputs (source pins and patch set).
# Inputs (environment):
#   DSX_SITE_REGISTRY          repository prefix, for example registry.example.com/team/dsx-site; empty: build only
#   DSX_SITE_REGISTRY_AUTH     podman auth file for that registry (optional)
#   DSX_SITE_ARTIFACT_PUBLISH  true: push what this run builds
# Sourced by dsx-site.sh, which defines log and fail.

catalog_auth_args() {
  if [[ ${DSX_SITE_REGISTRY_TLS_VERIFY:-true} == false ]]; then
    printf -- '--tls-verify=false\n'
  fi
  if [[ -n ${DSX_SITE_REGISTRY_AUTH:-} && -s $DSX_SITE_REGISTRY_AUTH ]]; then
    printf -- '--authfile\n%s\n' "$DSX_SITE_REGISTRY_AUTH"
  fi
}

# OCI repository names must be lowercase.
catalog_ref() { printf '%s/%s:%s' "$DSX_SITE_REGISTRY" "${1,,}" "$2"; }

# A registry answer that means "this artifact does not exist". Every other failure stops the run.
catalog_missing() {
  grep -qiE 'manifest unknown|manifest .*not found|name unknown|repository .*not found|reading manifest .*: .*not found|404' "$1"
}

catalog_extract() {
  local ref=$1 output=$2 container
  local -a auth
  container=$(podman create "$ref" /artifact) || return 1
  podman cp "$container:/artifact" "$output.pending" || { podman rm -f "$container" >/dev/null; return 1; }
  podman rm -f "$container" >/dev/null
  mv -f -- "$output.pending" "$output"
}

catalog_push() {
  local ref=$1 file=$2 context
  local -a auth
  mapfile -t auth < <(catalog_auth_args)
  context=$(mktemp -d)
  cp -- "$file" "$context/artifact"
  printf 'FROM scratch\nCOPY artifact /artifact\n' >"$context/Containerfile"
  podman build --quiet -t "$ref" -f "$context/Containerfile" "$context" >/dev/null || { rm -rf -- "$context"; return 1; }
  rm -rf -- "$context"
  podman push "${auth[@]}" --quiet "$ref" || return 1
  log "catalog: pushed $ref"
}

# catalog_get NAME TAG OUTPUT BUILDER [BUILDER ARGS...]
# BUILDER is called as BUILDER OUTPUT [ARGS...] and must write OUTPUT.
catalog_get() {
  local name=$1 tag=$2 output=$3 builder=$4 ref="" err
  shift 4
  if [[ -s $output ]]; then
    return 0
  fi
  local -a auth
  mapfile -t auth < <(catalog_auth_args)
  if [[ -n ${DSX_SITE_REGISTRY:-} ]]; then
    ref=$(catalog_ref "$name" "$tag")
    err=$(mktemp)
    if podman pull --quiet "${auth[@]}" "$ref" >/dev/null 2>"$err"; then
      rm -f -- "$err"
      catalog_extract "$ref" "$output" || fail "catalog: could not extract $ref"
      log "catalog: pulled $ref"
      return 0
    fi
    if ! catalog_missing "$err"; then
      cat -- "$err" >&2
      rm -f -- "$err"
      fail "catalog: lookup of $ref failed for a reason other than a missing artifact; not building"
    fi
    rm -f -- "$err"
    log "catalog: $ref is missing"
  else
    log "catalog: no repository configured; building $name:$tag"
  fi
  log "catalog: building $name:$tag"
  "$builder" "$output" "$@" || fail "catalog: build of $name:$tag failed"
  [[ -s $output ]] || fail "catalog: build of $name:$tag wrote no artifact"
  if [[ -n $ref && ${DSX_SITE_ARTIFACT_PUBLISH:-false} == true ]]; then
    catalog_push "$ref" "$output" || fail "catalog: push of $ref failed"
  fi
}

# Git over HTTPS with an optional token file (for private source repositories). Never puts the token in argv.
catalog_git() {
  if [[ -n ${DSX_SITE_GIT_TOKEN_FILE:-} && -s $DSX_SITE_GIT_TOKEN_FILE ]]; then
    GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=credential.helper \
      GIT_CONFIG_VALUE_0="!f() { echo username=x-access-token; printf 'password=%s\n' \"\$(cat '$DSX_SITE_GIT_TOKEN_FILE')\"; }; f" \
      git "$@"
  else
    git "$@"
  fi
}
