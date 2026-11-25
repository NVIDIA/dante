# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "region" {
  type    = string
  default = "us-west-2"
}

variable "instance_type" {
  type    = string
  default = "g5.4xlarge"
}

variable "name" {
  type        = string
  description = "The name to use for resources"
}

variable "public_key" {
  type        = string
  description = "The public key to add to the instance"
}

variable "allowed_cidrs" {
  type        = list(string)
  default     = []
  description = "CIDR blocks permitted to reach the instance. No inbound access is allowed by default."
}

variable "tags" {
  type        = map(string)
  default     = {}
  description = "Additional AWS resource tags to apply to the NemoClaw VM infrastructure."
}
