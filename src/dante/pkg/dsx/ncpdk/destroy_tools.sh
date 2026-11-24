#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
#
# Removes what install-ncpdk-tools recorded in NCPDK_DIR/.dante-ncpdk-tools.json,
# and only that: each /usr/local/bin link that still points into NCPDK_DIR/tools,
# and its folders under NCPDK_DIR (the NCPDK
# checkout with the collection environment, the deployctl build, the artifact
# catalog and the host tools). Each removal is verified; on a failure the script
# exits non-zero and keeps the record for a retry. Without a record it changes
# nothing. Other content of NCPDK_DIR, such as a site repository, and the
# materializer image in Docker stay.
# Inputs (environment): NCPDK_DIR, optional BIN_DIR (default /usr/local/bin).
# The last line of output is "NCPDK_TOOLS_DESTROY_RESULT <json>".
set -euo pipefail

die() { echo "ncpdk-tools-destroy: $*" >&2; exit 1; }
log() { echo "ncpdk-tools-destroy: $*"; }
D=${NCPDK_DIR:?}
bin=${BIN_DIR:-/usr/local/bin}
record=$D/.dante-ncpdk-tools.json
[ ! -L "$record" ] || die "$record is a symbolic link; nothing removed"
if [ ! -e "$record" ]; then
  log "no record of an installation in $D; nothing to remove"
  echo 'NCPDK_TOOLS_DESTROY_RESULT {"state":"absent"}'
  exit 0
fi
[ ! -L "$D" ] || die "$D is a symbolic link; nothing removed"
# Read and check the whole record before any removal: a record this script cannot trust stops it.
parsed=$(mktemp -d); trap 'rm -rf "$parsed"' EXIT
python3 - "$record" "$parsed" <<'PY' || die "the record $record cannot be read; nothing removed"
import json, os, re, sys
path, out = sys.argv[1:3]
with open(path) as f:
    doc = json.load(f)
if doc.get("schema") != "dante-ncpdk-tools/v1":
    sys.exit("unknown record schema")
folders, links = doc.get("folders", []), doc.get("links", [])
if not all(isinstance(v, list) and all(isinstance(x, str) for x in v) for v in (folders, links)):
    sys.exit("the record's folders and links must be lists of names")
if not set(folders) <= {"ncpdk", "deployctl", "catalog", "tools"}:
    sys.exit("the record names a folder this task does not make")
if not all(re.fullmatch(r"[a-z0-9][a-z0-9._-]{0,63}", n) for n in links):
    sys.exit("the record names an invalid link")
for key, values in (("folders", folders), ("links", links)):
    with open(os.path.join(out, key), "w") as f:
        f.write("".join(v + "\n" for v in values))
PY
removed=()

# 1. The host links, while each is still the one this task made.
while IFS= read -r name; do
  [ -n "$name" ] || continue
  link=$bin/$name
  if [ -L "$link" ]; then
    target=$(readlink "$link")
    case "$target" in
      */../*|*/./*|*/..|*/.) log "$link points elsewhere now; it is kept" ;;
      "$D/tools/$name"/*)
        sudo -n rm -f -- "$link" || die "cannot remove $link"
        [ ! -e "$link" ] && [ ! -L "$link" ] || die "$link is still there"
        removed+=("$link") ;;
      *) log "$link points elsewhere now; it is kept" ;;
    esac
  fi
done <"$parsed/links"

# 2. The folders, each a direct child of NCPDK_DIR.
while IFS= read -r folder; do
  [ -n "$folder" ] || continue
  [ ! -L "$D/$folder" ] || die "$D/$folder is a symbolic link, not the folder the install made"
  if [ -e "$D/$folder" ]; then
    # 32 is mountpoint's "not a mount point"; any other answer stops the removal.
    rc=0; mountpoint -q "$D/$folder" || rc=$?
    case $rc in
      32) ;;
      0) die "$D/$folder is a mount point, not the folder the install made" ;;
      *) die "cannot check whether $D/$folder is a mount point" ;;
    esac
    # A mount inside the folder (a bind mount, too) would take its files with it.
    rc=0; awk -v p="$D/$folder/" 'index($5, p) == 1 {f = 1} END {exit !f}' /proc/self/mountinfo || rc=$?
    case $rc in
      1) ;;
      0) die "something is mounted inside $D/$folder; nothing removed there" ;;
      *) die "cannot read the mounts; $D/$folder is kept" ;;
    esac
  fi
  if [ -e "$D/$folder" ]; then
    rm -rf --one-file-system -- "${D:?}/$folder" || die "cannot remove $D/$folder"
    [ ! -e "$D/$folder" ] || die "$D/$folder is still there"
    removed+=("$D/$folder")
  fi
done <"$parsed/folders"

# 3. The record, last.
rm -f -- "$record"
[ ! -e "$record" ] || die "$record is still there"
# The install dir itself only when nothing else is left in it.
if rmdir -- "$D" 2>/dev/null; then removed+=("$D"); fi
python3 -c 'import json, sys; print("NCPDK_TOOLS_DESTROY_RESULT " + json.dumps({"state": "removed", "removed": sys.argv[1:]}))' ${removed[@]+"${removed[@]}"}
