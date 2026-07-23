# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import tempfile

from ..webrtc_api import OmniverseAPI
import omni.usd
import carb

app = OmniverseAPI()


@app.request
def open_usd_stage(usd_url: str) -> bool:
    carb.log_info(f"Opening USD stage from {usd_url}")
    omni.usd.get_context().open_stage(usd_url)
    return True


## Restrict to just usda right now
## Let's not deal with byte mangling over the wire
## Requiring ascii will support the "small scene" requirement very well currently
@app.request
def open_usda_literal(usda_literal: str) -> bool:
    usda = tempfile.NamedTemporaryFile(mode="w+", delete=False, suffix=".usda")
    usda.write(usda_literal)
    usda.flush()
    usda.close()

    carb.log_info(f"Opening USDA stage from {usda.name}")
    omni.usd.get_context().open_stage(usda.name)
    return True
