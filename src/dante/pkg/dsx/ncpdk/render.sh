#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Renders one cluster's Argo CD manifests with the DSX OS SBOM materializer
# container, as NCPDK's "How the SBOM is applied" page describes, in a site
# Git repository on this host, and optionally commits the result.
# Inputs (environment): SITE_REPO_DIR, CLUSTER_NAME, SPEC_PATH (relative to the
# repository), SPEC_YAML, MATERIALIZER_IMAGE, optional MATERIALIZER_ARCHIVE (an
# image archive that holds MATERIALIZER_IMAGE), COMMIT ("true" or "false"),
# DRY_RUN_RENDER ("true" passes --dry-run to the container), SITE_FILES_JSON (a list of
# {"path", "content"} written to clusters/<cluster>/files before the render).
# The last line of output is "NCPDK_RENDER_RESULT <json>".
set -euo pipefail

die() { echo "ncpdk-render: $*" >&2; exit 1; }
for tool in git docker python3; do command -v "$tool" >/dev/null || die "$tool is required on the target host"; done

R=${SITE_REPO_DIR:?}
if [ ! -d "$R/.git" ]; then
  mkdir -p "$R"
  git -C "$R" init -q -b main
fi
mkdir -p "$R/$(dirname "$SPEC_PATH")"
printf '%s\n' "$SPEC_YAML" > "$R/$SPEC_PATH"
# Site files the SBOM reads at render time (for example NICo's siteFiles) live beside the specification.
site_files=0
if [ -n "${SITE_FILES_JSON:-}" ] && [ "$SITE_FILES_JSON" != null ] && [ "$SITE_FILES_JSON" != "[]" ]; then
  site_files=$(python3 - "$R/clusters/$CLUSTER_NAME/files" "$SITE_FILES_JSON" <<'PY'
import json, os, sys
root, files = sys.argv[1], json.loads(sys.argv[2])
for f in files:
    p = os.path.normpath(os.path.join(root, f["path"]))
    if not p.startswith(root + os.sep):
        sys.exit("ncpdk-render: site file path escapes the files folder: " + f["path"])
    os.makedirs(os.path.dirname(p), exist_ok=True)
    old = None
    if os.path.exists(p):
        with open(p, encoding="utf-8") as current:
            old = current.read()
    if old != f["content"]:
        with open(p + ".tmp", "w", encoding="utf-8") as out:
            out.write(f["content"])
        os.chmod(p + ".tmp", 0o644)
        os.replace(p + ".tmp", p)
print(len(files))
PY
  )
fi
# The container composes the specification into .extended.* beside it.
grep -qxF '.extended.*' "$R/.gitignore" 2>/dev/null || echo '.extended.*' >> "$R/.gitignore"

# Docker needs root unless the SSH user is in the docker group.
dk() { if docker info >/dev/null 2>&1; then docker "$@"; else sudo -n docker "$@"; fi; }
# The image install-ncpdk-tools built (or pulled from its registry) comes as an archive: Docker must hold the
# archive's image under the tag; the archive is loaded when it does not.
if [ -n "${MATERIALIZER_ARCHIVE:-}" ]; then
  [ -s "$MATERIALIZER_ARCHIVE" ] || die "the materializer image archive $MATERIALIZER_ARCHIVE is missing"
  # The IDs the archive's image can have: its config digest (Docker's classic image store) and, in an OCI archive,
  # the digest of the index.json entry that names the tag (the containerd image store, Docker 29's default).
  want=$(python3 - "$MATERIALIZER_ARCHIVE" "$MATERIALIZER_IMAGE" <<'PY'
import json, os, sys, tarfile
with tarfile.open(sys.argv[1]) as archive:
    manifest = json.load(archive.extractfile("manifest.json"))
    ids = ["sha256:" + os.path.basename(manifest[0]["Config"]).removesuffix(".json")]
    if "index.json" in archive.getnames():
        for entry in json.load(archive.extractfile("index.json")).get("manifests", []):
            name = entry.get("annotations", {}).get("io.containerd.image.name", "")
            if sys.argv[2] in (name, name.removeprefix("docker.io/library/")):
                ids.append(entry["digest"])
print(" ".join(ids))
PY
  ) || die "cannot read the image ID from $MATERIALIZER_ARCHIVE"
  # holds_archive_image: whether Docker holds the archive's image under the tag, by either ID.
  holds_archive_image() {
    local id
    id=$(dk image inspect -f '{{.Id}}' "$MATERIALIZER_IMAGE" 2>/dev/null) || return 1
    case " $want " in *" $id "*) return 0 ;; esac
    return 1
  }
  if ! holds_archive_image; then
    dk load -q <"$MATERIALIZER_ARCHIVE" >/dev/null || die "cannot load the materializer image archive"
    holds_archive_image || die "the archive does not hold $MATERIALIZER_IMAGE"
  fi
elif ! dk image inspect "$MATERIALIZER_IMAGE" >/dev/null 2>&1; then
  dk pull -q "$MATERIALIZER_IMAGE" >/dev/null || die "cannot pull the materializer image"
fi
args=()
[ "${DRY_RUN_RENDER:-false}" = true ] && args+=(--dry-run)
log=$(mktemp)
set +e
dk run --rm -v "$R:/work" -u "$(id -u):$(id -g)" "$MATERIALIZER_IMAGE" ${args[@]+"${args[@]}"} "$SPEC_PATH" 2>&1 | tee "$log"
rc=${PIPESTATUS[0]}
set -e
[ "$rc" -eq 0 ] || die "the materializer failed (exit $rc)"
warnings=$(grep -c '^warning:' "$log" || true)
rm -f "$log"

out="materialized_files/$CLUSTER_NAME"
apps=0
if [ "${DRY_RUN_RENDER:-false}" != true ]; then
  [ -d "$R/$out/apps" ] || die "the materializer wrote no $out/apps"
  if grep -rn '<no value>' "$R/$out" >/dev/null; then
    grep -rln '<no value>' "$R/$out" | sed 's/^/  unresolved template key in /' >&2
    die "the render has unresolved template keys; fix the materialize specification"
  fi
  apps=$(python3 -c 'import json,sys; print(len(json.load(open(sys.argv[1])).get("apps", [])))' "$R/$out/apps.json" 2>/dev/null || echo 0)
fi

commit="" changed=false
if [ "${COMMIT:-true}" = true ] && [ "${DRY_RUN_RENDER:-false}" != true ]; then
  git -C "$R" add -- .gitignore "$SPEC_PATH" "$out"
  [ "$site_files" = 0 ] || git -C "$R" add -- "clusters/$CLUSTER_NAME/files"
  if ! git -C "$R" diff --cached --quiet; then
    git -C "$R" -c user.name=DANTE -c user.email=dante@localhost commit -q -m "Render $CLUSTER_NAME with $MATERIALIZER_IMAGE"
    changed=true
  fi
  commit=$(git -C "$R" rev-parse HEAD 2>/dev/null || true)
fi

python3 - "$R" "$SPEC_PATH" "$out" "$commit" "$changed" "$apps" "$warnings" "$site_files" <<'PY'
import json, sys
r, spec, out, commit, changed, apps, warnings, site_files = sys.argv[1:9]
print("NCPDK_RENDER_RESULT " + json.dumps({
    "site_repo_dir": r, "spec_path": r + "/" + spec, "output_dir": r + "/" + out, "commit": commit,
    "changed": changed == "true", "apps": int(apps), "warnings": int(warnings),
    "site_files": int(site_files),
}))
PY
