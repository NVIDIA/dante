#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Adapt the upstream Scout loader to the lab's configured PXE endpoint. The
# squashfs, Scout binary, kernel and existing explicit rootfs override stay intact.
set -eu
input=$(realpath "${1:?Scout EFI input is required}")
output=$(realpath -m "${2:?Scout EFI output is required}")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
objcopy --dump-section .linux=kernel --dump-section .initrd=initrd.img \
  --dump-section .osrel=osrel --dump-section .cmdline=cmdline \
  --dump-section .uname=uname "$input"
mkdir rootfs
cd rootfs
zstd -dc ../initrd.img | cpio -idm --quiet
python3 - <<'PY'
from pathlib import Path
p = Path('etc/rc.local')
s = p.read_text()
old = '    newrootfsurl="http://carbide-static-pxe.forge/public/blobs/internal/${arch}/scout.squashfs"'
new = r'''    pxe_base_url=$(sed -n 's/.*\bpxe_uri=\([^ ]*\).*/\1/p' /proc/cmdline)
    pxe_base_url=${pxe_base_url:-http://carbide-static-pxe.forge}
    newrootfsurl="${pxe_base_url%/}/public/blobs/internal/${arch}/scout.squashfs"'''
if old in s:
    if s.count(old) != 1:
        raise SystemExit('ambiguous Scout rootfs URL; inspect the upstream loader')
    p.write_text(s.replace(old, new))
elif new not in s:
    raise SystemExit('unsupported Scout loader; inspect its PXE URL handling')
# systemd's default /run limit is too small for the native 2.5 GiB Scout
# squashfs on an 8 GiB lab host. This changes the limit, not allocated RAM.
s = p.read_text()
anchor = '    curl -sSf -o "${ROOTFS_IMAGE_FILE}" "${rootfsurl}" 2> "${CURL_ERR}"'
resize = '    mount -o remount,size=50% /run || return 1'
if resize not in s:
    if s.count(anchor) != 1:
        raise SystemExit('unsupported Scout squashfs download path')
    p.write_text(s.replace(anchor, resize + '\n' + anchor))
PY
sh -n etc/rc.local
find . -print0 | cpio --null -o --format=newc --quiet | zstd -T2 -10 -o ../initrd-fixed.img
cd ..
ukify build --linux=kernel --initrd=initrd-fixed.img --cmdline=@cmdline \
  --os-release=@osrel --uname="$(tr -d '\000' < uname)" --output="$output"
