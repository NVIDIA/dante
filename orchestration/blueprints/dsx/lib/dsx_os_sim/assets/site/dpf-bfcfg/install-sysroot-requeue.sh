#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
#
# Vendored unchanged (apart from this note) from DANTE src/dante/pkg/dsx/nico_vm/assets/adapter/install-sysroot-requeue.sh
# at NVIDIA/dante#159's head 0c178531 (introduced in 320c4794), until #159 merges; make-bfcfg-suffix.py runs it.
#
# After a hard reset, systemd-fsck-root replays the root file system journal,
# and udev can then re-probe the root partition. systemd-fsck-root is bound to
# that device, so systemd stops it, silently cancels the sysroot.mount,
# initrd-root-fs.target and initrd-parse-etc.service jobs, and the initramfs
# then waits forever. Install an initramfs unit that starts those jobs again
# when /sysroot is still not mounted after initrd-fs.target. In a normal boot
# /sysroot is mounted and the unit does nothing.
set -euo pipefail

# The bf.cfg install hook pipes this script into bash, which reads a piped
# script as it runs it. Define every step in a function and run it with stdin
# closed, so that dracut, lsinitrd or any other child cannot read the rest of
# the script.
main() {
    cat >/etc/systemd/system/dante-sysroot-requeue.service <<'UNIT'
[Unit]
Description=Start the root file system mount again if the initramfs lost its job
DefaultDependencies=no
ConditionPathExists=/etc/initrd-release
After=initrd-fs.target
Before=initrd.target dracut-mount.service dracut-pre-pivot.service

[Service]
Type=oneshot
ExecStart=/bin/sh -c 'grep -q " /sysroot " /proc/mounts && exit 0; echo "dante-sysroot-requeue: /sysroot is not mounted after initrd-fs.target; starting the root mount again" >/dev/kmsg; udevadm settle -t 60 || :; systemctl start initrd-root-fs.target && exec systemctl start initrd-parse-etc.service'

[Install]
WantedBy=initrd.target
UNIT
    install -d -m 0755 /etc/systemd/system/initrd.target.wants
    ln -sfn ../dante-sysroot-requeue.service /etc/systemd/system/initrd.target.wants/dante-sysroot-requeue.service
    install -d -m 0755 /etc/dracut.conf.d
    cat >/etc/dracut.conf.d/90-dante-sysroot-requeue.conf <<'CONF'
install_items+=" /etc/systemd/system/dante-sysroot-requeue.service /etc/systemd/system/initrd.target.wants/dante-sysroot-requeue.service /usr/bin/grep "
CONF

    # Use the target's installed kernels, never the installer's running kernel.
    local count=0 modules version image backup
    for modules in /lib/modules/*; do
        [ -d "$modules" ] || continue
        version=${modules##*/}
        [ -f "/boot/vmlinuz-$version" ] || continue
        image="/boot/initrd.img-$version"
        backup="$image.dante-sysroot-requeue.orig"
        [ ! -e "$image" ] || cp -a "$image" "$backup"
        if ! rebuild "$image" "$version"; then
            # Keep a bootable initramfs: the unit is a recovery aid, not a
            # requirement for the first boot.
            [ ! -e "$backup" ] || mv -f "$backup" "$image"
            printf 'DANTE_SYSROOT_REQUEUE_INITRAMFS_FAILED kernel=%s: restored the original initramfs\n' "$version" >&2
            return 1
        fi
        rm -f "$backup"
        count=$((count+1))
        printf 'DANTE_SYSROOT_REQUEUE_INITRAMFS_READY kernel=%s\n' "$version"
    done
    [ "$count" -gt 0 ] || { echo 'DANTE_SYSROOT_REQUEUE_INITRAMFS_FAILED: no installed kernel found' >&2; return 1; }
}

# Rebuild one initramfs and confirm that it carries the unit and grep.
rebuild() {
    local image=$1 version=$2 listing
    dracut --force "$image" "$version" || return
    listing=$(lsinitrd "$image") || return
    grep -q 'dante-sysroot-requeue.service' <<<"$listing" || return
    grep -q 'initrd.target.wants/dante-sysroot-requeue.service' <<<"$listing" || return
    grep -q 'usr/bin/grep$' <<<"$listing" || return
}

main </dev/null
