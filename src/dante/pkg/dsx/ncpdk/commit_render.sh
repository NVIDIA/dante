#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Commits a render that render.sh wrote without committing: the
# specification, materialized_files/<cluster> and the cluster's site files.
# render-ncpdk-site runs it after the pull preflight passes, so a render that
# cannot be pulled never reaches the branch that Argo CD reads.
# Inputs (environment): SITE_REPO_DIR, CLUSTER_NAME, SPEC_PATH, MATERIALIZER_IMAGE.
# The last line of output is "NCPDK_COMMIT_RESULT <json>".
set -euo pipefail

die() { echo "ncpdk-render: $*" >&2; exit 1; }
R=${SITE_REPO_DIR:?}
out="materialized_files/${CLUSTER_NAME:?}"
[ -d "$R/$out" ] || die "there is no render at $R/$out to commit"
git -C "$R" add -- .gitignore "${SPEC_PATH:?}" "$out"
[ ! -d "$R/clusters/$CLUSTER_NAME/files" ] || git -C "$R" add -- "clusters/$CLUSTER_NAME/files"
changed=false
if ! git -C "$R" diff --cached --quiet; then
  git -C "$R" -c user.name=DANTE -c user.email=dante@localhost commit -q -m "Render $CLUSTER_NAME with ${MATERIALIZER_IMAGE:?}"
  changed=true
fi
commit=$(git -C "$R" rev-parse HEAD)
echo "NCPDK_COMMIT_RESULT {\"commit\":\"$commit\",\"changed\":$changed}"
