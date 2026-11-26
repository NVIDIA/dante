# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

[group("dsx codex plugin")]
[working-directory: "./src/dsx/dsx-codex-plugin"]
dsx-codex-plugin-test:
    python3 -m unittest discover -s tests -v
