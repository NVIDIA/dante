# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0
[group("dsx-workshop")]
[working-directory: "./src/dsx/workshop"]
dsx-workshop-embed:
    node scripts/build.cjs --embed

[group("dsx-workshop")]
[working-directory: "./src/dsx/workshop"]
dsx-workshop-build:
    node scripts/build.cjs

[group("dsx-workshop")]
[working-directory: "./src/dsx/workshop"]
dsx-workshop-test:
    node --test tests/*.test.cjs

# Compatibility names for existing local automation.
alias workshop-embed := dsx-workshop-embed
alias workshop-build := dsx-workshop-build
alias workshop-test := dsx-workshop-test
