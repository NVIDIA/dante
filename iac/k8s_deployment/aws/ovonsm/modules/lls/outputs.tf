# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

output "load_balancer_arn" {
  description = "ARN of the LLS Network Load Balancer"
  value       = aws_lb.lls_nlb.arn
}

output "load_balancer_dns_name" {
  description = "DNS name of the LLS Network Load Balancer"
  value       = aws_lb.lls_nlb.dns_name
}

output "target_group_arn" {
  description = "ARN of the LLS UDP target group"
  value       = aws_lb_target_group.lls_udp_tg.arn
}

output "listener_arn" {
  description = "ARN of the LLS UDP listener"
  value       = aws_lb_listener.lls_udp_listener.arn
}
