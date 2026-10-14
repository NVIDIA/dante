#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

"""Read virtual instances and VM images through their saved service endpoints."""
from dsx_service_read import main

if __name__ == '__main__':
    raise SystemExit(main('vmaas'))
