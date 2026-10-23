#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Compatibility entry point for the shared build-host Docker adapter."""
from pathlib import Path
import runpy

shared = Path(__file__).resolve().parents[2] / "src/dante/pkg/dsx/buildhost/assets/docker-cargo-cache.py"
globals().update(runpy.run_path(str(shared), run_name=__name__))
