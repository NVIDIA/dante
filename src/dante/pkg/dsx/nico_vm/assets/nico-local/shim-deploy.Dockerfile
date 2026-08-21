# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

FROM 127.0.0.1:5000/nico/nico-hardware-shim-deploy:nico-local

COPY dpu/vm-nico-dpu-agent.service /payload/vm-nico-dpu-agent.service
