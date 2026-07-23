# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

from ..webrtc_api import OmniverseAPI
import omni.usd

app = OmniverseAPI()


@app.request
def random_color(r: float, g: float, b: float) -> bool:
    stage = omni.usd.get_context().get_stage()
    for prim in stage.Traverse():
        try:
            prim.GetAttribute("primvars:displayColor").Set([[r, g, b]])
        except:
            pass
    return True
