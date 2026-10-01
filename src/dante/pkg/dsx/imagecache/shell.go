// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package imagecache shares strict registry lookup between local and SSH builds.
package imagecache

// ShellHelpers returns Bash functions using the builder's normal Docker
// credentials. Status 3 is reserved for a confirmed missing manifest. In
// particular, authorization failures and a missing architecture are fatal.
func ShellHelpers() string { return shellHelpers }

const shellHelpers = `
dante_registry_image_exists() {
  local image="$1" error_file status http_status_prefix nonmissing_http_status
  error_file="$(mktemp)" || return 1
  if docker manifest inspect "$image" >/dev/null 2>"$error_file"; then
    rm -f "$error_file"
    return 0
  else
    status=$?
  fi
  # A missing-manifest phrase can occur inside another HTTP failure. Recognize
  # status diagnostics, including Docker's HEAD/GET request form, rather than
  # arbitrary numbers in repository names, ports, or image tags. A bare 404 is
  # insufficient: the missing-manifest phrase below is still required.
  http_status_prefix='(^|[^[:alnum:]_./-])(HTTP(/[0-9.]+)?[[:space:]]+(status([[:space:]]+code)?[[:space:]:=]*)?|HTTP[[:space:]]*:[[:space:]]+|status[[:space:]]+(code[[:space:]:=]*)?|status[[:space:]]*:[[:space:]]+|status[[:space:]]*=[[:space:]]*|status from (HEAD|GET) request to [^[:space:]]+:[[:space:]]+)'
  nonmissing_http_status='([1-35-9][0-9]{2}|40[0-35-9]|4[1-9][0-9])([^[:alnum:]_./-]|$)'
  if ! grep -Eiq 'unauthorized|authentication required|access denied|requested access.*denied|forbidden|too many requests|timeout|timed out|connection|certificate|no such host' "$error_file" &&
     ! grep -Eiq "${http_status_prefix}${nonmissing_http_status}" "$error_file" &&
     grep -Eiq 'manifest unknown|no such manifest|manifest_unknown' "$error_file"; then
    rm -f "$error_file"
    return 3
  fi
  printf 'Cannot inspect registry image %s (status %s):\n' "$image" "$status" >&2
  cat "$error_file" >&2
  rm -f "$error_file"
  return 1
}
dante_detect_platform_inspect() {
  local help versions api major minor
  [ -z "${_dante_platform_inspect_supported:-}" ] || return 0
  help=$(docker image inspect --help) || return 1
  if ! printf '%s\n' "$help" | grep -Eq -- '(^|[[:space:]])--platform([[:space:]]|$)'; then
    _dante_platform_inspect_supported=false
    return 0
  fi
  # A newer CLI may be connected to an older daemon, or explicitly use an
  # older DOCKER_API_VERSION. Both sides must support inspect's platform flag.
  versions=$(docker version --format '{{.Client.APIVersion}} {{.Server.APIVersion}}') || return 1
  set -- $versions
  [ "$#" -eq 2 ] || { echo 'Cannot determine Docker API versions for platform inspection' >&2; return 1; }
  _dante_platform_inspect_supported=true
  for api in "$@"; do
    case "$api" in *.*) ;; *) _dante_platform_inspect_supported=; echo 'Invalid Docker API version for platform inspection' >&2; return 1 ;; esac
    major=${api%%.*}
    minor=${api#*.}
    case "$major:$minor" in *[!0-9:]*|:*|*:) _dante_platform_inspect_supported=; echo 'Invalid Docker API version for platform inspection' >&2; return 1 ;; esac
    if [ "$major" -lt 1 ] || { [ "$major" -eq 1 ] && [ "$minor" -lt 49 ]; }; then
      _dante_platform_inspect_supported=false
    fi
  done
}
dante_pull_cached_image() {
  local image="$1" platform="${2:-}" local_image="${3:-}" status actual_platform
  if dante_registry_image_exists "$image"; then
    if [ -n "$platform" ]; then
      docker pull --platform "$platform" "$image" || return 1
      # Docker can successfully pull a single-platform manifest even when it
      # does not match --platform. Inspect the selected variant: containerd can
      # retain native and foreign siblings under the same reference.
      dante_detect_platform_inspect || return 1
      if [ "$_dante_platform_inspect_supported" = true ]; then
        actual_platform=$(docker image inspect --platform "$platform" --format '{{.Os}}/{{.Architecture}}' "$image") || return 1
      else
        actual_platform=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$image") || return 1
      fi
      if [ "$actual_platform" != "$platform" ]; then
        printf 'Registry image %s has platform %s; required %s\n' "$image" "$actual_platform" "$platform" >&2
        return 1
      fi
    else
      docker pull "$image" || return 1
    fi
    if [ -n "$local_image" ] && [ "$image" != "$local_image" ]; then
      docker tag "$image" "$local_image" || return 1
    fi
    return 0
  else
    status=$?
    return "$status"
  fi
}
dante_publish_cached_image() {
  local local_image="$1" image="$2" status
  if dante_registry_image_exists "$image"; then
    printf 'Registry image already exists; retaining %s\n' "$image"
    return 0
  else
    status=$?
    [ "$status" -eq 3 ] || return "$status"
  fi
  if [ "$local_image" != "$image" ]; then
    docker tag "$local_image" "$image" || return 1
  fi
  docker push "$image" || return 1
}
`
