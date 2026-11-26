# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

variable "project_name" {
  description = "Name of the project"
  type        = string
}

variable "environment" {
  description = "Environment name (e.g., dev, staging, prod)"
  type        = string
}

variable "name" {
  description = "Name prefix for all resources (alternative to project_name-environment combination)"
  type        = string
  default     = null
}

variable "create_nat_gateways" {
  description = "Whether to create NAT gateways"
  type        = bool
  default     = true
}

variable "tags" {
  description = "A map of tags to add to all resources"
  type        = map(string)
  default     = {}
}

variable "vpc_cidr" {
  description = "CIDR block for the VPC (only used if creating new VPC)"
  type        = string
  default     = null
}

variable "availability_zones" {
  description = "List of availability zones to use (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "private_subnet_cidrs" {
  description = "List of CIDR blocks for private subnets (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "public_subnet_cidrs" {
  description = "List of CIDR blocks for public subnets (only used if creating new VPC)"
  type        = list(string)
  default     = null
}

variable "vpc_id" {
  description = "ID of existing VPC to use. If null, a new VPC will be created"
  type        = string
  default     = null
}

variable "private_subnet_ids" {
  description = "List of existing private subnet IDs to use when using existing VPC"
  type        = list(string)
  default     = []
}

variable "public_subnet_ids" {
  description = "List of existing public subnet IDs to use when using existing VPC"
  type        = list(string)
  default     = []
}

variable "subnets" {
  description = "List of subnet IDs to use when using existing VPC"
  type        = list(string)
  default     = []
} 

variable "enable_flow_logs" {
  description = "Enable VPC Flow Logs"
  type        = bool
  default     = false
}

variable "flow_logs_traffic_type" {
  description = "The type of traffic to capture (ACCEPT, REJECT, ALL)"
  type        = string
  default     = "ALL"
  validation {
    condition     = contains(["ACCEPT", "REJECT", "ALL"], var.flow_logs_traffic_type)
    error_message = "flow_logs_traffic_type must be one of ACCEPT, REJECT, or ALL."
  }
}

variable "flow_logs_retention_in_days" {
  description = "CloudWatch Logs retention in days for VPC Flow Logs"
  type        = number
  default     = 30
}

variable "flow_logs_log_group_name" {
  description = "Optional explicit CloudWatch Log Group name for VPC Flow Logs. If null, a name will be derived."
  type        = string
  default     = null
}
