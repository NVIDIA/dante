#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
if [ "$#" = 3 ] && [ "$1" = -o ] && [ "$2" = rw,remount ] && [ "$3" = /sys ]; then
    opts=$(findmnt -n -o OPTIONS --mountpoint /sys)
    case ",$opts," in
        *,rw,*)
            # Verify that these are the allocated HBN veths and a real kernel
            # sysfs write succeeds. Preserve the ownership alias used by CNI.
            for link in /sys/class/net/*_if; do
                alias=$(cat "$link/ifalias")
                case "$alias" in dsxsf[0-3][0-9]) ;; *) exit 1 ;; esac
                printf '%s\n' "$alias" > "$link/ifalias"
            done
            exit 0 ;;
    esac
fi
exec /bin/mount "$@"
