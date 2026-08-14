# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

[group("nico ui")]
[working-directory: "./src/dsx/nico-ui"]
nico-ui-build:
    npm run build

[group("nico ui")]
[working-directory: "./src/dsx/nico-ui"]
nico-ui-embed:
    node scripts/build.js --embed

[group("nico ui")]
[working-directory: "./src/dsx/nico-ui"]
nico-ui-test:
    npm test

[group("nico ui")]
[working-directory: "./src/dsx/nico-ui"]
nico-ui-check:
    npm run check
