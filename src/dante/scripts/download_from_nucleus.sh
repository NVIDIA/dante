#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -eu

export DANTE_IMAGE=${DANTE_IMAGE:-nvcr.io/nvidia/omniverse/omni-dante-app:109.0.0-v25.12.9.1}
export SERVER=${SERVER}
export DIR=${DIR}

export OMNI_USER=${OMNI_USER:-'$omni-api-token'}
export OMNI_PASS=${OMNI_PASS}

mkdir -p $PWD/out
chmod 777 $PWD/out

docker run --rm -i \
  --entrypoint /app/kit/python.sh \
  -v "$PWD/out:/out" \
  -e OMNI_USER="${OMNI_USER}" \
  -e OMNI_PASS="${OMNI_PASS}" \
  -e SERVER="${SERVER}" \
  -e DIR="${DIR}" \
  "$DANTE_IMAGE" - <<EOF
import os
import sys
from pathlib import Path
import omni.client as oc

def log_cb(thread, component, level, message):
    print(f"[py][{component}] {message}")

def is_dir(entry):
    return (entry.flags & oc.ItemFlags.CAN_HAVE_CHILDREN) == oc.ItemFlags.CAN_HAVE_CHILDREN

def walk_copy(src_url, local_dir):
    os.makedirs(local_dir, exist_ok=True)
    result, entries = oc.list(src_url)
    if result != oc.Result.OK:
        print(f"list failed: {src_url} -> {result}")
        return result

    for e in entries:
        name = e.relative_path.rstrip("/")
        child_src = f"{src_url.rstrip('/')}/{name}"
        child_local = os.path.join(local_dir, name)

        if is_dir(e):
            r = walk_copy(child_src, child_local)
            if r != oc.Result.OK:
                return r
        else:
            os.makedirs(os.path.dirname(child_local), exist_ok=True)
            dst_file_url = Path(child_local).as_uri()
            r = oc.copy(child_src, dst_file_url, oc.CopyBehavior.OVERWRITE)
            if r != oc.Result.OK:
                print(f"copy failed: {child_src} -> {dst_file_url} : {r}")
                return r

    return oc.Result.OK


VERBOSE = os.environ.get("VERBOSE", "0") in ("1", "true", "TRUE", "yes", "on")
if VERBOSE:
    def log_cb(thread, component, level, message):
        print(f"[py][{component}] {message}")
    oc.set_log_level(oc.LogLevel.DEBUG)
    oc.set_log_callback(log_cb)
else:
    oc.set_log_level(oc.LogLevel.WARNING)  # or ERROR for quieter

oc.initialize()

server = os.environ["SERVER"].replace("omniverse://", "").strip("/")
dir_path = os.environ["DIR"].strip("/")
src = f"omniverse://{server}/{dir_path}" if dir_path else f"omniverse://{server}"

result = walk_copy(src, "/out")
print("final:", result)

oc.shutdown()
sys.exit(0 if result == oc.Result.OK else 1)
EOF
