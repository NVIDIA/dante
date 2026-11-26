# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "vpc_id" {
  description = "The ID of the VPC"
  value       = local.vpc_id
}

output "private_subnet_ids" {
  description = "List of private subnet IDs"
  value       = local.private_subnet_ids
}

output "public_subnet_ids" {
  description = "List of public subnet IDs"
  value       = local.public_subnet_ids
}

output "private_subnets_with_azs" {
  description = "List of maps with private subnet IDs and their availability zones"
  value = local.create_vpc ? [
    for idx, subnet in aws_subnet.private : {
      subnet_id         = subnet.id
      availability_zone = subnet.availability_zone
      cidr_block        = subnet.cidr_block
    }
  ] : []
}

output "public_subnets_with_azs" {
  description = "List of maps with public subnet IDs and their availability zones"
  value = local.create_vpc ? [
    for idx, subnet in aws_subnet.public : {
      subnet_id         = subnet.id
      availability_zone = subnet.availability_zone
      cidr_block        = subnet.cidr_block
    }
  ] : []
}

output "nat_gateway_ids" {
  description = "List of NAT Gateway IDs"
  value       = local.create_vpc ? aws_nat_gateway.this[*].id : []
} 
