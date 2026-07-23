# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

locals {
  default_allowed_cidrs = jsondecode(file("${path.module}/allowed_cidrs.json"))
}
