#!/usr/bin/env python3
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
"""Generate canonical DSX deploy, teardown and separate redeployment workspaces."""
import importlib.util
from pathlib import Path
import sys

# Reuse the established renderer and its profile validation. Existing saved
# workspace entrypoints remain available while the public interface uses DSX.
_renderer = Path(__file__).resolve().parents[2] / "generate-nico-microk8s-workspace/scripts"
sys.path.insert(0, str(_renderer))
# Both entrypoints have the same filename. Load the shared renderer by its exact
# location and a distinct module name so it cannot resolve to this wrapper.
_spec = importlib.util.spec_from_file_location("dsx_workspace_renderer", _renderer / "generate_workspace.py")
if _spec is None or _spec.loader is None:
    raise ImportError("Cannot load the shared workspace renderer")
_renderer_module = importlib.util.module_from_spec(_spec)
sys.modules[_spec.name] = _renderer_module
_spec.loader.exec_module(_renderer_module)

_renderer_module.__doc__ = __doc__

if __name__ == "__main__":
    # Full DSX generation does not register the standalone StratumSIM plugin.
    _renderer_module.main(plugin_names=("full_destroy", "full_deploy", "redeploy"))
