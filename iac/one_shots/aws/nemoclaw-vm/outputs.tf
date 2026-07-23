# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "name" {
  value = local.vm_name
}

output "ip" {
  value = aws_instance.test.public_ip
}

output "private_ip" {
  value = aws_instance.test.private_ip
}

output "instance_id" {
  value = aws_instance.test.id
}

output "public_dns" {
  value = aws_instance.test.public_dns
}

output "availability_zone" {
  value = aws_instance.test.availability_zone
}

output "associate_public_ip_address" {
  value = local.associate_public_ip_address
}

output "ssm_enabled" {
  value = local.enable_ssm
}

output "ssm_target" {
  value = aws_instance.test.id
}

output "iam_instance_profile" {
  value = local.instance_profile_name
}

output "ingress_tcp_ports" {
  value = local.tcp_ports
}

output "vpc_id" {
  value = local.shared_vpc_id
}

output "subnet_id" {
  value = local.instance_subnet_id
}
