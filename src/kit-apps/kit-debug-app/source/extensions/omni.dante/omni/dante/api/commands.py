# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import carb
from ..webrtc_api import OmniverseAPI
import omni.kit.commands

app = OmniverseAPI()


@app.request
def command_execute(name: str, **kwargs) -> bool:
    print(kwargs)
    ok = omni.kit.commands.execute(name, **kwargs)
    return True


@app.request
def command_undo() -> bool:
    omni.kit.undo.undo()
    return True
