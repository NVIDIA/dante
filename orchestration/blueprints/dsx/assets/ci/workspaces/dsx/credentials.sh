#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# The workspace validator sources this fixture only for offline dry-runs.
if [[ "${DANTE_GLOBAL_EXECUTIONMODE:-}" != "dry-run" ]]; then
    printf '%s\n' 'DSX CI credentials are synthetic and require dry-run mode.' >&2
    return 1 2>/dev/null || exit 1
fi

export NICO_DEV_CLIENT_SECRET=synthetic-ci-client-credential
export NICO_DEV_ADMIN_PASSWORD=synthetic-ci-admin-credential
