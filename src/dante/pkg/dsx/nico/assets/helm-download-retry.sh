#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

# Helmfile selects this temporary wrapper through HELMFILE_HELM_BINARY.
# These commands resolve/download the chart before applying any release.
case ${1:-} in
  install|upgrade|pull|template) ;;
  repo)
    # Adding a repository only fetches its index and updates the local cache.
    # Retrying this read must not restart setup or replay earlier releases.
    [[ ${2:-} == add ]] || exec "$DANTE_NICO_HELM_BINARY" "$@"
    ;;
  *) exec "$DANTE_NICO_HELM_BINARY" "$@" ;;
esac

# The chart's legacy registry contains only amd64 for the pinned operator.
# Its upstream GHCR repository publishes the same tags for both architectures.
# Keep the chart-selected version. A fallback values file precedes caller files,
# so an explicit mirror can override it using ordinary Helm value precedence.
fallback_values=
case $(uname -m) in
  aarch64|arm64)
    if [[ ${1:-} == install || ${1:-} == upgrade || ${1:-} == template ]]; then
      for argument in "$@"; do
        if [[ $argument == postgres-operator/postgres-operator ]]; then
          fallback_values=$(mktemp "$DANTE_NICO_HELM_RETRY_DIR/postgres-values.XXXXXXXX")
          printf '%s\n' '{"image":{"registry":"ghcr.io","repository":"zalando/postgres-operator"}}' >"$fallback_values"
          set -- "$@" --values "$fallback_values"
          break
        fi
      done
    fi
    ;;
esac

# Helmfile adds every repository again for each release it syncs. One added
# earlier in this setup run already has a current index.
repo_marker=
if [[ ${1:-} == repo && ${2:-} == add ]]; then
  repo_marker=$DANTE_NICO_HELM_RETRY_DIR/repo-$(printf '%s\0' "$@" | sha256sum | cut -d ' ' -f 1)
  [[ ! -e $repo_marker ]] || exit 0
fi
errors=$(mktemp "$DANTE_NICO_HELM_RETRY_DIR/stderr.XXXXXXXX")
trap 'rm -f -- "$errors"; if [[ -n $fallback_values ]]; then rm -f -- "$fallback_values"; fi' EXIT
# Select the Helm release operand, never the chart basename or a flag value.
# Paths stay separate argv entries; no shell evaluation or source chart edits.
if [[ ${1:-} == install || ${1:-} == upgrade ]]; then
  caller_values=$(python3 - "$@" <<'DANTE_PREREQUISITE_VALUES'
import json, os, sys
args = sys.argv[2:]
takes_value = set('''--namespace -n --kubeconfig --kube-context --kube-apiserver --kube-token --kube-ca-file --kube-tls-server-name --kube-as-user --kube-as-group --registry-config --repository-cache --repository-config --version --values -f --set --set-string --set-file --set-json --set-literal --timeout --description --history-max --post-renderer --post-renderer-args --repo --username --password --ca-file --cert-file --key-file --keyring --output -o --labels -l --name-template'''.split())
release = ''
i = 0
while i < len(args):
    argument = args[i]
    if argument == '--':
        if i + 1 < len(args): release = args[i + 1]
        break
    if argument in takes_value:
        i += 2
    elif argument.startswith('-'):
        i += 1
    else:
        release = argument
        break
config = json.loads(os.environ.get('DANTE_NICO_HELM_RELEASE_VALUES', '{}')) or {}
for file in config.get(release, {}).get('values_files', []) or []:
    if not os.path.isabs(file) or any(c in file for c in '\x00\r\n') or not os.path.isfile(file) or not os.access(file, os.R_OK):
        raise SystemExit('NICo prerequisite values file is missing, unreadable, or invalid')
    print(file)
DANTE_PREREQUISITE_VALUES
)
  while IFS= read -r values_file; do
    [[ -z $values_file ]] || set -- "$@" --values "$values_file"
  done <<<"$caller_values"
fi
for ((attempt=1; attempt<=DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS; attempt++)); do
  if "$DANTE_NICO_HELM_BINARY" "$@" 2>"$errors"; then
    cat "$errors" >&2
    [[ -z $repo_marker ]] || : >"$repo_marker"
    exit 0
  else
    status=$?
  fi
  cat "$errors" >&2
  # Match only Helm's bare chart-archive download errors: an HTTP status or a
  # host name that did not resolve. In particular,
  # INSTALLATION/UPGRADE FAILED, hooks, API failures, 4xx authorization/not-found,
  # TLS validation, cancellation, and readiness timeouts must not replay a release.
  retryable=false
  if [[ ${1:-} == repo ]]; then
    if grep -Eq '^Error: looks like "https?://[^[:space:]]+" is not a valid chart repository or cannot be reached: Get "https?://[^[:space:]]+/index[.]yaml": .*([Cc]lient[.]Timeout|context deadline exceeded|i/o timeout|server misbehaving|temporary failure in name resolution|connection reset by peer)' "$errors"; then
      retryable=true
    fi
  elif grep -Eq '^Error: failed to fetch https?://[^[:space:]]+[.]tgz([?][^[:space:]]*)? : (429|500|502|503|504)( [^[:cntrl:]]*)?$' "$errors"; then
    retryable=true
  elif grep -Eq '^Error: Get "https?://[^[:space:]"]+[.]tgz([?][^[:space:]"]*)?": dial tcp: lookup [^[:space:]]+( on [^[:space:]]+)?: (read udp [^[:space:]]+: )?(server misbehaving|i/o timeout|[Tt]emporary failure in name resolution)$' "$errors"; then
    # The chart archive's host name did not resolve; nothing was applied.
    retryable=true
  fi
  if [[ $status != 1 ]] ||
     [[ $(grep -c '^Error:' "$errors") != 1 ]] ||
     [[ $retryable != true ]]; then
    exit "$status"
  fi
  if ((attempt == DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS)); then
    printf 'NICo prerequisite chart download exhausted %s attempt(s)\n' "$attempt" >&2
    exit "$status"
  fi
  delay=$(awk -v base="$DANTE_NICO_HELM_DOWNLOAD_DELAY" -v attempt="$attempt" 'BEGIN { print base * attempt }')
  printf 'NICo prerequisite chart download failed (attempt %s/%s); retrying in %ss\n' \
    "$attempt" "$DANTE_NICO_HELM_DOWNLOAD_ATTEMPTS" "$delay" >&2
  sleep "$delay"
done
