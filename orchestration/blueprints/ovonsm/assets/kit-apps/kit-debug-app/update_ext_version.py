# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

import os
import sys

import tomli
import tomli_w

with open(sys.argv[1], "rb") as f:
    data = tomli.load(f)

version = os.getenv("DANTE_EXT_VERSION", None)
if version is None:
    version = "0.0.0-dev.local"
data["package"]["version"] = version

# Carbonite's TOML parser doesn't like this key for some reason
del data["test"]

with open(sys.argv[1], "wb") as f:
    tomli_w.dump(data, f)

# Print the generated configuration for build logs.
print(tomli_w.dumps(data))
