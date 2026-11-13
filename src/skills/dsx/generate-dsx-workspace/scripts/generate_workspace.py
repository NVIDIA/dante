#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Generate canonical DSX deploy, teardown and separate redeployment workspaces."""
from pathlib import Path
import sys

# Reuse the established renderer and its profile validation. Existing saved
# workspace entrypoints remain available while the public interface uses DSX.
_renderer = Path(__file__).resolve().parents[2] / "generate-nico-microk8s-workspace/scripts"
sys.path.insert(0, str(_renderer))
import generate_workspace as _renderer_module

_renderer_module.__doc__ = __doc__

if __name__ == "__main__":
    # Full DSX generation does not register the standalone StratumSIM plugin.
    _renderer_module.main(plugin_names=("full_destroy", "full_deploy", "redeploy"))
