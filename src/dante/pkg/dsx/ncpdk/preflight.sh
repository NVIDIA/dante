#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Checks that the registries serve every image and chart a render pulls to
# this host with the configured credentials, without pulling it: an image's
# manifest (docker manifest inspect) and a chart's metadata (helm show chart).
# NGC (nvcr.io and helm.ngc.nvidia.com) is reached with the NGC API key as
# $oauthtoken; other registries anonymously. The logins live in a private
# temporary folder that the script removes.
# Inputs (environment): IMAGES_JSON (a list of image references), CHARTS_JSON
# (a list of {"repo_url", "chart", "version"}), optional NGC_API_KEY.
# The last line of output is "NCPDK_PREFLIGHT_RESULT <json>" with the
# references that cannot be pulled under "failed".
set -euo pipefail

die() { echo "ncpdk-preflight: $*" >&2; exit 1; }
for tool in docker helm python3; do command -v "$tool" >/dev/null || die "$tool is required on the target host"; done
key=${NGC_API_KEY:-}
unset NGC_API_KEY
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
export DOCKER_CONFIG=$tmp/docker HELM_CONFIG_HOME=$tmp/helm/config HELM_CACHE_HOME=$tmp/helm/cache \
  HELM_REGISTRY_CONFIG=$tmp/helm/registry.json HELM_REPOSITORY_CONFIG=$tmp/helm/repositories.yaml \
  HELM_REPOSITORY_CACHE=$tmp/helm/cache/repository
mkdir -p "$DOCKER_CONFIG" "$HELM_CONFIG_HOME" "$HELM_REPOSITORY_CACHE"
if [ -n "$key" ]; then
  # The key goes to both clients on stdin, never on a command line.
  printf '%s' "$key" | python3 -c 'import base64, json, os, sys
auth = base64.b64encode(b"$oauthtoken:" + sys.stdin.buffer.read()).decode()
fd = os.open(os.path.join(os.environ["DOCKER_CONFIG"], "config.json"), os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w") as f:
    json.dump({"auths": {"nvcr.io": {"auth": auth}}}, f)'
  # shellcheck disable=SC2016 # the literal NGC user name
  printf '%s' "$key" | helm registry login nvcr.io --username '$oauthtoken' --password-stdin >/dev/null 2>&1 ||
    die "helm cannot log in to nvcr.io with the NGC API key"
fi
# Both lists are read and checked before any check runs: input this script cannot read stops it.
python3 - "${IMAGES_JSON:-[]}" "${CHARTS_JSON:-[]}" "$tmp/images" "$tmp/charts" <<'PY' || die "the image and chart lists cannot be read"
import json, sys
images, charts = json.loads(sys.argv[1]), json.loads(sys.argv[2])
if not isinstance(images, list) or not isinstance(charts, list) or not all(isinstance(c, dict) for c in charts):
    sys.exit("the image and chart lists must be JSON lists")
if not all(isinstance(i, str) and i and not i.startswith("-") and "\n" not in i and "\t" not in i for i in images):
    sys.exit("an image reference is not one line of text")
with open(sys.argv[3], "w") as f:
    f.write("".join(i + "\n" for i in images))
with open(sys.argv[4], "w") as f:
    for c in charts:
        fields = [c["repo_url"], c["chart"], c.get("version") or "-"]
        if not all(isinstance(v, str) and v and not v.startswith("-") and "\n" not in v and "\t" not in v for v in fields):
            sys.exit("a chart entry is not one line of text")
        f.write("\t".join(fields) + "\n")
PY
failed=()
images=0 charts=0
while IFS= read -r image; do
  [ -n "$image" ] || continue
  images=$((images + 1))
  docker manifest inspect "$image" >/dev/null 2>&1 || failed+=("image $image")
done <"$tmp/images"
n=0
while IFS=$'\t' read -r repo chart version; do
  [ -n "$chart" ] || continue
  charts=$((charts + 1)) n=$((n + 1))
  version_args=()
  [ "$version" = - ] || version_args=(--version "$version")
  case $repo in
    http://*|https://*)
      creds=()
      # shellcheck disable=SC2016 # the literal NGC user name
      case $repo in https://helm.ngc.nvidia.com/*) [ -z "$key" ] || creds=(--username '$oauthtoken' --password-stdin) ;; esac
      if printf '%s' "$key" | helm repo add "preflight-$n" "$repo" ${creds[@]+"${creds[@]}"} >/dev/null 2>&1 &&
        helm show chart "preflight-$n/$chart" "${version_args[@]}" >/dev/null 2>&1; then
        :
      else
        failed+=("chart $repo $chart ${version#-}")
      fi ;;
    *)
      helm show chart "oci://${repo#oci://}/$chart" "${version_args[@]}" >/dev/null 2>&1 || failed+=("chart ${repo#oci://}/$chart ${version#-}") ;;
  esac
done <"$tmp/charts"
python3 -c 'import json, sys; print("NCPDK_PREFLIGHT_RESULT " + json.dumps({"images": int(sys.argv[1]), "charts": int(sys.argv[2]), "failed": sys.argv[3:]}))' \
  "$images" "$charts" ${failed[@]+"${failed[@]}"}
