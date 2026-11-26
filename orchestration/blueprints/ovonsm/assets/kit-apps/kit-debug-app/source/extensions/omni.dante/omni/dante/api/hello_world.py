# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

from ..webrtc_api import OmniverseAPI

app = OmniverseAPI()


@app.request
def hello_world(name: str) -> str:
    return f"Hello {name}"
