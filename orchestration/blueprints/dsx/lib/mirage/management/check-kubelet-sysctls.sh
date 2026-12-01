#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
# Runs on the outer host. The management kubelet sees these sysctls read-only.
mismatches=''
for setting in vm.overcommit_memory=1 kernel.panic=10 kernel.panic_on_oops=1; do
    key=${setting%=*}
    expected=${setting#*=}
    actual=$(sysctl -n "$key" 2>/dev/null) || actual=unreadable
    if [ "$actual" != "$expected" ]; then
        mismatches="$mismatches $key=$actual (expected $expected)"
    fi
done
if [ -n "$mismatches" ]; then
    echo "DSX_MANAGEMENT_ERROR=Management kubelet host sysctls:$mismatches" >&2
    exit 1
fi
