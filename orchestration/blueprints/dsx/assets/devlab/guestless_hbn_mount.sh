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
            if [ -f /usr/share/ifupdown2/addons/devlab_fnn.py ]; then
                conf=/etc/network/ifupdown2/addons.conf
                tmp=$(mktemp "${conf}.XXXXXX")
                trap 'rm -f "$tmp"' EXIT
                awk '
                    /^(pre-up|post-up|pre-down),devlab_fnn$/ {next}
                    /^pre-up,address$/ {print "pre-up,devlab_fnn"; pre++}
                    /^post-up,/ && !post++ {print "post-up,devlab_fnn"}
                    /^pre-down,/ && !down++ {print "pre-down,devlab_fnn"}
                    {print}
                    END {if (pre != 1 || !post || !down) exit 1}
                ' "$conf" > "$tmp"
                chmod --reference="$conf" "$tmp"
                mv "$tmp" "$conf"
            fi
            exit 0 ;;
    esac
fi
exec /bin/mount "$@"
