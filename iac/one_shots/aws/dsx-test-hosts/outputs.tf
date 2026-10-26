# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "hosts" {
  description = "Nonsecret host identities and connection details."
  value = {
    for name, host in aws_instance.hosts : name => {
      instance_id       = host.id
      instance_type     = host.instance_type
      architecture      = var.instances[name].architecture
      ami_id            = host.ami
      availability_zone = host.availability_zone
      public_ip         = aws_eip.hosts[name].public_ip
      private_ip        = host.private_ip
      ssh_command       = "ssh ubuntu@${aws_eip.hosts[name].public_ip}"
      ssm_command       = var.enable_ssm ? "aws ssm start-session --region ${var.region} --target ${host.id}" : null
    }
  }
}

output "vpc_id" {
  value = aws_vpc.this.id
}
