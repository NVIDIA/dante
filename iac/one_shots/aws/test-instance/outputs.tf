# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "ip" {
  value = aws_instance.test.public_ip
}

output "instance_id" {
  value = aws_instance.test.id
}

output "public_dns" {
  value = aws_instance.test.public_dns
}
