#!/bin/sh
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
set -eu
set -a
. /etc/vm/environment
set +a
exec /usr/local/bin/nico-hardware-shim
