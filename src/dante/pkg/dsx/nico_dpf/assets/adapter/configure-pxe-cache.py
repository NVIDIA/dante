#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Add cache boundaries to staged copies of the pinned PXE publishers."""
from pathlib import Path
import os
import shlex
import shutil
import sys


def replace(text, old, new, count=1):
    if text.count(old) != count:
        raise ValueError(f"DPF PXE source contract changed: expected {count} occurrences of {old!r}")
    return text.replace(old, new)


def wire(source):
    adapter = source / "dante"
    pxe = source / "library/nico/lab/build-pxe-artifacts.sh"
    text = pxe.read_text()
    start = text.index("builder_ready=false\n")
    end = text.index("\ndocker run --rm --privileged", start)
    original = text[start:end]
    build_start = original.index('    docker pull "$builder_base_image"')
    build_end = original.index("\n  fi\nfi", build_start)
    (adapter / "pxe-builder-source.sh").write_text('''#!/usr/bin/env bash
set -euo pipefail
prep_container=
trap '[[ -z "$prep_container" ]] || docker rm --force "$prep_container" >/dev/null 2>&1' EXIT
''' + original[build_start:build_end] + "\n")
    text = text[:start] + 'dante_dpf_prepare_pxe_builder "$builder_image" "$builder_base_image"\n' + text[end:]
    hook = 'source "$DANTE_DPF_SOURCE/dante/image-cache.sh"\nsource "$DANTE_DPF_SOURCE/dante/pxe-cache.sh"\n'
    text = replace(text, "set -euo pipefail\n", "set -euo pipefail\n" + hook)
    text = replace(text, "work_dir=$(mktemp -d /var/tmp/nico-local-pxe.XXXXXX)", '''if dante_dpf_restore_static "$artifact_image" "$artifact_base_image" "$source_dir" "$asset_root" "$image_arch"; then
  exit 0
else
  cache_status=$?
  [[ "$cache_status" == 3 ]] || exit "$cache_status"
fi
work_dir=$(mktemp -d /var/tmp/nico-local-pxe.XXXXXX)''')
    text = replace(text, '''printf '%s\\n' "$artifact_image"''', '''dante_dpf_publish_static "$artifact_image" "$image_arch"
printf '%s\\n' "$artifact_image"''')
    pxe.write_text(text)
    final = source / "library/nico/lab/publish-dpu-image.sh"
    text = replace(final.read_text(), "set -euo pipefail\n", "set -euo pipefail\n" + hook)
    text = replace(text, "work_dir=$(mktemp -d /var/tmp/nico-local-install-images.XXXXXX)", '''if dante_dpf_restore_final "$@"; then
  exit 0
else
  cache_status=$?
  [[ "$cache_status" == 3 ]] || exit "$cache_status"
fi
work_dir=$(mktemp -d /var/tmp/nico-local-install-images.XXXXXX)''')
    text = replace(text, '''printf '%s\\n' "$artifact_image"''', '''dante_dpf_publish_final "$artifact_image"
printf '%s\\n' "$artifact_image"''')
    final.write_text(text)


def standalone(runtime, source):
    runtime.mkdir(parents=True, exist_ok=True)
    for name in ["bin", "boot-artifacts", "install-images", "mkosi-cache"]:
        (runtime / name).mkdir(exist_ok=True)
    lab = source / "library/nico/lab"
    shutil.copytree(lab / "boot-artifacts", runtime / "boot-artifacts", dirs_exist_ok=True)
    pxe = lab / "build-pxe-artifacts.sh"
    text = pxe.read_text()
    for old, new, count in [
        ("source_root=/usr/share/nico-local/source", "source_root=" + shlex.quote(os.environ.get("DANTE_DPF_NICO_SOURCE", "")), 1),
        ("asset_root=/usr/share/nico-local/boot-artifacts", "asset_root=" + shlex.quote(str(runtime / "boot-artifacts")), 1),
        ("mkosi_cache=/var/cache/nico-local-mkosi", "mkosi_cache=" + shlex.quote(str(runtime / "mkosi-cache")), 1),
        ("/usr/share/nico/forge-scout", shlex.quote(os.environ.get("DANTE_DPF_SCOUT", "")), 2),
        ("/usr/local/libexec/nico-local-oci-append", shlex.quote(str(runtime / "bin/oci-append")), 2),
        ("/usr/local/libexec/nico-local-installer-media", shlex.quote(str(runtime / "bin/installer-media")), 1),
        ('rm -rf "$mkosi_cache"\nsync\nfstrim --all --verbose', "# Retain the dedicated package cache.", 1),
        ("fstrim --all --verbose", "# No host filesystem trim.", 1),
    ]:
        text = replace(text, old, new, count)
    pxe.write_text(text)
    wire(source)


if __name__ == "__main__":
    if sys.argv[1] == "wire":
        wire(Path(sys.argv[2]))
    else:
        standalone(Path(sys.argv[2]), Path(sys.argv[3]))
