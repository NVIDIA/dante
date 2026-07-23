# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM python:3.13

WORKDIR /tests

COPY . .

RUN pip3 install rust-just

RUN pip3 install -r requirements.txt

## TODO acwrenn
## Launch this as a non-root user
