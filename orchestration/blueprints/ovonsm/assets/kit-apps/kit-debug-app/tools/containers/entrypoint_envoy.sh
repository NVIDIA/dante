#!/usr/bin/env bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -e
exec /usr/bin/supervisord -c /etc/supervisor/conf.d/supervisord.conf "$@"
