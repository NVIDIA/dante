#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
case "${1:-}" in
    scout) shift ;;
    guestless-host)
        shift
        exec /usr/local/bin/entrypoint /sbin/init "$@"
        ;;
esac
exec /usr/local/bin/dsx-scout "$@"
