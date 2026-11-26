#!/bin/bash
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

#
# This is a wrapper script for the dante binary.
# It sets the umask to 0000, which allows the dante binary to write to the
# output directory.
#

umask 0000
dante "$@"