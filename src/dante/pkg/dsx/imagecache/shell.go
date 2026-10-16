// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package imagecache shares strict registry lookup between local and SSH builds.
package imagecache

import "strings"

// ShellHelpers returns Bash functions using the builder's normal Docker
// credentials. Status 3 is reserved for a confirmed missing manifest. In
// particular, authorization denials and a missing architecture are fatal.
func ShellHelpers() string { return shellHelpers }

const shellHelpers = `
dante_registry_permanent_failure() {
  grep -Eiq 'unauthorized|authentication required|access denied|requested access.*denied|forbidden|permission denied|certificate|x509|digest.*(mismatch|invalid|verification failed)|(mismatch|invalid|unexpected).*digest|checksum|no matching manifest|no image found in manifest list|wrong platform|unsupported platform|invalid (reference|manifest|config|argument)|unsupported (manifest|config|protocol)|unknown flag|unknown shorthand flag|flag provided but not defined|(context|operation) cancel(l)?ed|does not match.*platform|cannot connect to the Docker daemon|is the docker daemon running|no such file or directory|no such host' "$1"
}
dante_registry_transient_failure() {
  local error_file="$1" http_status_prefix
  # Match HTTP diagnostics, not numbers embedded in image tags or URLs. Token
  # service failures can say "failed to authorize" before a retryable POST 503.
  http_status_prefix='(^|[^[:alnum:]_./-])(HTTP(/[0-9.]+)?[[:space:]]+(status([[:space:]]+code)?[[:space:]:=]*)?|HTTP[[:space:]]*:[[:space:]]+|status[[:space:]]+(code[[:space:]:=]*)?|status[[:space:]]*:[[:space:]]+|status[[:space:]]*=[[:space:]]*|status from (HEAD|GET|POST|PUT|PATCH|DELETE) request to [^[:space:]]+:[[:space:]]+)'
  if grep -Eiq "${http_status_prefix}(401|403|404)([^[:alnum:]_./-]|$)" "$error_file" ||
     dante_registry_permanent_failure "$error_file"; then
    return 1
  fi
  grep -Eiq "${http_status_prefix}(408|429|500|502|503|504)([^[:alnum:]_./-]|$)|(^|[[:space:]:])(408 Request Timeout|429 Too Many Requests|500 Internal Server Error|502 Bad Gateway|503 Service Unavailable|504 Gateway Timeout)([[:space:]:]|$)|too many requests|timeout|timed out|context deadline exceeded|connection (reset|refused|aborted)|broken pipe|temporary failure in name resolution|server misbehaving|network (is )?unreachable|no route to host|unexpected EOF|(^|[[:space:]:])EOF([[:space:]]|$)" "$error_file"
}
dante_registry_retry() {
  local error_file="$1" attempt=1 delay=2 status
  shift
  while :; do
    # Keep stdout streaming, including push digests. Truncate stderr per attempt
    # so a final manifest miss is not confused with an earlier transient error.
    if "$@" 2>"$error_file"; then
      cat "$error_file" >&2
      return 0
    else
      status=$?
    fi
    if [ "$status" -ge 128 ] || [ "$attempt" -ge 5 ] || ! dante_registry_transient_failure "$error_file"; then
      return "$status"
    fi
    cat "$error_file" >&2
    printf 'Transient registry failure; retrying in %ss (attempt %s/5).\n' "$delay" "$((attempt + 1))" >&2
    sleep "$delay" || return $?
    attempt=$((attempt + 1))
    delay=$((delay * 2))
  done
}
dante_registry_transfer() {
  local error_file status
  error_file=$(mktemp) || return 1
  if dante_registry_retry "$error_file" "$@"; then
    rm -f "$error_file"
    return 0
  else
    status=$?
  fi
  cat "$error_file" >&2
  rm -f "$error_file"
  # Status 3 belongs only to registry-confirmed missing manifests. Preserve
  # signal termination so callers do not accidentally continue after a cancel.
  [ "$status" -lt 128 ] || return "$status"
  return 1
}
dante_registry_image_exists() {
  local image="$1" error_file status http_status_prefix nonmissing_http_status
  error_file="$(mktemp)" || return 1
  if dante_registry_retry "$error_file" docker manifest inspect "$image" >/dev/null; then
    rm -f "$error_file"
    return 0
  else
    status=$?
  fi
  if [ "$status" -ge 128 ]; then
    cat "$error_file" >&2
    rm -f "$error_file"
    return "$status"
  fi
  # A missing-manifest phrase can occur inside another HTTP failure. Recognize
  # status diagnostics, including Docker's HEAD/GET request form, rather than
  # arbitrary numbers in repository names, ports, or image tags. A bare 404 is
  # insufficient: the missing-manifest phrase below is still required.
  http_status_prefix='(^|[^[:alnum:]_./-])(HTTP(/[0-9.]+)?[[:space:]]+(status([[:space:]]+code)?[[:space:]:=]*)?|HTTP[[:space:]]*:[[:space:]]+|status[[:space:]]+(code[[:space:]:=]*)?|status[[:space:]]*:[[:space:]]+|status[[:space:]]*=[[:space:]]*|status from (HEAD|GET|POST|PUT|PATCH|DELETE) request to [^[:space:]]+:[[:space:]]+)'
  nonmissing_http_status='([1-35-9][0-9]{2}|40[0-35-9]|4[1-9][0-9])([^[:alnum:]_./-]|$)'
  if ! dante_registry_transient_failure "$error_file" &&
     ! dante_registry_permanent_failure "$error_file" &&
     ! grep -Eiq 'too many requests|timeout|timed out|connection' "$error_file" &&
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
      dante_registry_transfer docker pull --platform "$platform" "$image" || return $?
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
      dante_registry_transfer docker pull "$image" || return $?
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
  dante_registry_transfer docker push "$image" || return $?
}
`

// ShellHelpersForInsecureRegistry keeps normal TLS behavior for every other host.
// Callers must opt in through configuration; this does not alter Docker daemon trust.
func ShellHelpersForInsecureRegistry(host string) string {
	quoted := "'" + strings.ReplaceAll(host, "'", "'\"'\"'") + "'"
	inspect := `
dante_registry_inspect_selected() {
 if [[ "${1%%/*}" == ` + quoted + ` ]]; then
   docker manifest inspect --insecure "$1"
 else
   docker manifest inspect "$1"
 fi
}
`
	return inspect + strings.Replace(shellHelpers, `docker manifest inspect "$image"`, `dante_registry_inspect_selected "$image"`, 1)
}
