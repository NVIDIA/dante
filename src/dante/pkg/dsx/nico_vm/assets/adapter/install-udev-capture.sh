#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs inside the installed BFB OS, before its first boot.
set -euo pipefail
# Keep diagnostics available on the first installed boot, before DPF can
# apply the flavor's kernel parameters to subsequent boots.
install -d -m 0755 /etc/default/grub.d
cat >/etc/default/grub.d/99-dante-udev-debug.cfg <<'GRUB'
for dante_debug_arg in rd.debug rd.udev.log_level=debug systemd.log_level=debug systemd.log_target=console log_buf_len=16M rd.systemd.debug_shell=ttyAMA0 rd.systemd.mask=dracut-cmdline-ask.service; do
    case " ${GRUB_CMDLINE_LINUX:-} " in
        *" $dante_debug_arg "*) ;;
        *) GRUB_CMDLINE_LINUX="${GRUB_CMDLINE_LINUX:+$GRUB_CMDLINE_LINUX }$dante_debug_arg";;
    esac
done
unset dante_debug_arg
GRUB
module=/usr/lib/dracut/modules.d/99dante-udev-capture
install -d -m 0755 "$module"
cat >"$module/module-setup.sh" <<'MODULE'
#!/bin/bash
check() { return 0; }
depends() { echo systemd-initrd; }
install() {
    inst_multiple udevadm strace systemctl grep sleep date cat gzip base64 install
    inst_simple "$moddir/dante-udev-capture.service" "$systemdsystemunitdir/dante-udev-capture.service"
    inst_simple "$moddir/dante-udev-debug-directory.service" "$systemdsystemunitdir/dante-udev-debug-directory.service"
    inst_simple "$moddir/dante-udev-trace.service" "$systemdsystemunitdir/dante-udev-trace.service"
    inst_simple "$moddir/trace-udev.sh" /usr/lib/dante/trace-udev.sh
    inst_simple "$moddir/udev-debug.conf" "$systemdsystemunitdir/systemd-udevd.service.d/90-dante-debug.conf"
    "$SYSTEMCTL" --root "$initdir" add-wants initrd.target dante-udev-capture.service
    "$SYSTEMCTL" --root "$initdir" add-wants initrd.target dante-udev-trace.service
}
MODULE
chmod 0755 "$module/module-setup.sh"
cat >"$module/dante-udev-capture.service" <<'UNIT'
[Unit]
Description=Capture early block device kernel and udev events
DefaultDependencies=no
Before=systemd-udev-trigger.service initrd-switch-root.target
Conflicts=initrd-switch-root.target

[Service]
Type=simple
UMask=0077
ExecStart=/usr/bin/udevadm monitor --kernel --udev --property --subsystem-match=block
# udevadm line-buffers output and prints this only after both subscriptions
# are active. Bound the wait so capture failure cannot hang boot indefinitely.
ExecStartPost=/bin/sh -c 'i=0; while [ "$$i" -lt 200 ]; do grep -q "^KERNEL - the kernel uevent" /run/udev-block-events.log && exit 0; i=$$((i+1)); sleep 0.05; done; exit 1'
TimeoutStartSec=15
StandardOutput=append:/run/udev-block-events.log
StandardError=append:/run/udev-block-events.log
UNIT
cat >"$module/udev-debug.conf" <<'UNIT'
[Unit]
Requires=dante-udev-debug-directory.service
After=dante-udev-debug-directory.service

[Service]
Environment=LIBBLKID_DEBUG=all
StandardError=append:/run/dante-udev-debug/blkid.log
UNIT
cat >"$module/dante-udev-debug-directory.service" <<'UNIT'
[Unit]
Description=Prepare initramfs udev diagnostic output directory
DefaultDependencies=no
Before=systemd-udevd.service

[Service]
Type=oneshot
# systemd opens StandardError before setting up RuntimeDirectory. Prepare
# this directory in a separate ordered unit before udev can be executed.
ExecStart=/usr/bin/install -d -m 0700 /run/dante-udev-debug
UNIT
cat >"$module/dante-udev-trace.service" <<'UNIT'
[Unit]
Description=Trace initramfs udev filesystem probes
DefaultDependencies=no
Requires=systemd-udevd.service
After=systemd-udevd.service
Before=systemd-udev-trigger.service initrd-switch-root.target
Conflicts=initrd-switch-root.target

[Service]
Type=simple
UMask=0077
ExecStart=/usr/lib/dante/trace-udev.sh start
ExecStartPost=/usr/lib/dante/trace-udev.sh ready
TimeoutStartSec=15
KillMode=control-group
StandardOutput=append:/run/dante-udev-debug/strace-status.log
StandardError=append:/run/dante-udev-debug/strace-status.log
UNIT
cat >"$module/trace-udev.sh" <<'TRACE'
#!/bin/sh
set -eu
pid=$(systemctl show systemd-udevd.service --property=MainPID --value)
case "$pid" in ''|0|*[!0-9]*) echo 'udevd has no valid MainPID' >&2; exit 1;; esac
traced() { grep -Eq '^TracerPid:[[:space:]]+[1-9][0-9]*' "/proc/$1/status"; }
trace() {
    exec strace -f -ttt -T -yy -s 128 \
        -e trace=%file,%fstat,%fstatfs,read,readv,pread64,preadv,preadv2,lseek,ioctl,close,fcntl,flock,mmap,munmap,%process "$@"
}
case "${1:-}" in
    start)
        {
            printf 'udevd_pid=%s\nepoch=' "$pid"
            date +%s.%N
            printf 'uptime='
            cat /proc/uptime
            strace -V
        } > /run/dante-udev-debug/metadata.log
        # Attach rather than wrap ExecStart: preserve udev's main PID,
        # notification behavior, capabilities, and syscall restrictions.
        trace -o /run/dante-udev-debug/syscalls.log -p "$pid" &
        tracer=$!
        i=0
        until traced "$pid"; do
            [ "$i" -lt 200 ] || exit 1
            kill -0 "$tracer"
            i=$((i+1))
            sleep 0.05
        done
        # Following forks covers new workers. Attach existing workers only
        # after the manager is traced, closing the worker-enumeration race.
        for worker in $(cat "/proc/$pid/task/$pid/children"); do
            if [ -e "/proc/$worker/status" ] && ! traced "$worker"; then
                trace -o "/run/dante-udev-debug/worker-$worker.log" -p "$worker" &
            fi
        done
        wait "$tracer"
        ;;
    ready)
        i=0
        while [ "$i" -lt 200 ]; do
            ready=true
            traced "$pid" || ready=false
            for worker in $(cat "/proc/$pid/task/$pid/children"); do
                if [ -e "/proc/$worker/status" ] && ! traced "$worker"; then
                    ready=false
                fi
            done
            if "$ready"; then
                echo DANTE_UDEV_SYSCALL_TRACE_ATTACHED
                exit 0
            fi
            i=$((i+1))
            sleep 0.05
        done
        echo 'udevd syscall tracer did not attach before coldplug' >&2
        exit 1
        ;;
    *) exit 2;;
esac
TRACE
chmod 0755 "$module/trace-udev.sh"

# Use the target's installed kernels, never the installer's running kernel.
count=0
for modules in /lib/modules/*; do
    [ -d "$modules" ] || continue
    version=${modules##*/}
    [ -f "/boot/vmlinuz-$version" ] || continue
    image="/boot/initrd.img-$version"
    dracut --force --add dante-udev-capture "$image" "$version"
    listing=$(lsinitrd "$image")
    grep -q 'dante-udev-capture.service' <<<"$listing"
    grep -q 'initrd.target.wants/dante-udev-capture.service' <<<"$listing"
    grep -q 'initrd.target.wants/dante-udev-trace.service' <<<"$listing"
    grep -q '90-dante-debug.conf' <<<"$listing"
    grep -q 'dante-udev-debug-directory.service' <<<"$listing"
    grep -q 'usr/bin/strace' <<<"$listing"
    count=$((count+1))
    printf 'DANTE_UDEV_CAPTURE_INITRAMFS_READY kernel=%s\n' "$version"
done
[ "$count" -gt 0 ]
