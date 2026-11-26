# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

terraform {
  required_version = ">= 1.0.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 4.0"
    }
  }
}

# Data sources to fetch existing VPCs for overlap detection
data "aws_vpcs" "all" {}

data "aws_vpc" "existing" {
  for_each = toset(data.aws_vpcs.all.ids)
  id       = each.value
}

# External data source to check for CIDR overlaps
data "external" "cidr_overlap" {
  count = local.create_vpc ? 1 : 0
  
  program = ["python3", "${path.module}/cidr_overlap_check.py"]
  query = {
    new_cidr      = var.vpc_cidr
    existing_cidrs = jsonencode([for v in data.aws_vpc.existing : v.cidr_block])
  }
}

locals {
  vpc_id = var.vpc_id != null ? var.vpc_id : aws_vpc.this[0].id
  create_vpc = var.vpc_id == null
  
  # CIDR overlap detection results
  cidr_overlap = local.create_vpc ? data.external.cidr_overlap[0].result["overlap"] : "false"
  overlapping_cidrs = local.create_vpc ? data.external.cidr_overlap[0].result["overlapping_cidrs"] : "[]"
}

# Create VPC if not using existing one
resource "aws_vpc" "this" {
  count = local.create_vpc ? 1 : 0

  cidr_block           = var.vpc_cidr
  enable_dns_hostnames = true
  enable_dns_support   = true

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-vpc"
    }
  )

  lifecycle {
    ignore_changes = [
      tags,
    ]
    
    # Prevent VPC creation if CIDR overlaps with existing VPCs
    #precondition {
    #  condition     = !local.cidr_overlap
    #  error_message = "VPC CIDR ${var.vpc_cidr} overlaps with existing VPC(s): ${join(", ", jsondecode(local.overlapping_cidrs))}. Please choose a different CIDR block."
    #}
  }
}

# Create public subnets
resource "aws_subnet" "public" {
  count = local.create_vpc ? length(var.availability_zones) : 0

  vpc_id                  = aws_vpc.this[0].id
  cidr_block              = var.public_subnet_cidrs[count.index]
  availability_zone       = var.availability_zones[count.index]
  map_public_ip_on_launch = true

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-public-${count.index + 1}"
      "kubernetes.io/role/elb" = "1"
    }
  )
}

# Create private subnets
resource "aws_subnet" "private" {
  count = local.create_vpc ? length(var.availability_zones) : 0

  vpc_id            = aws_vpc.this[0].id
  cidr_block        = var.private_subnet_cidrs[count.index]
  availability_zone = var.availability_zones[count.index]

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-private-${count.index + 1}"
      "kubernetes.io/role/internal-elb" = "1"
    }
  )
}

# Internet Gateway
resource "aws_internet_gateway" "this" {
  count = local.create_vpc ? 1 : 0

  vpc_id = aws_vpc.this[0].id

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-igw"
    }
  )
}

# NAT Gateway Elastic IPs
resource "aws_eip" "nat" {
  count  = local.create_vpc && var.create_nat_gateways ? length(var.availability_zones) : 0
  tags = merge(
    var.tags,
    {
      Name = "${var.name}-nat-eip-${count.index + 1}"
    }
  )
}

# NAT Gateways
resource "aws_nat_gateway" "this" {
  count         = local.create_vpc && var.create_nat_gateways ? length(var.availability_zones) : 0
  allocation_id = aws_eip.nat[count.index].id
  subnet_id     = aws_subnet.public[count.index].id
  tags = merge(
    var.tags,
    {
      Name = "${var.name}-nat-${count.index + 1}"
    }
  )
  depends_on = [aws_internet_gateway.this]
}

# Route tables for public subnets
resource "aws_route_table" "public" {
  count = local.create_vpc ? 1 : 0

  vpc_id = aws_vpc.this[0].id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.this[0].id
  }

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-public-rt"
    }
  )
}

# Route tables for private subnets
resource "aws_route_table" "private" {
  count = local.create_vpc ? length(var.availability_zones) : 0

  vpc_id = aws_vpc.this[0].id

  route {
    cidr_block     = "0.0.0.0/0"
    nat_gateway_id = aws_nat_gateway.this[count.index].id
  }

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-private-rt-${count.index + 1}"
    }
  )

  depends_on = [aws_nat_gateway.this]
}

# Route table associations for public subnets
resource "aws_route_table_association" "public" {
  count = local.create_vpc ? length(var.availability_zones) : 0

  subnet_id      = aws_subnet.public[count.index].id
  route_table_id = aws_route_table.public[0].id
}

# Route table associations for private subnets
resource "aws_route_table_association" "private" {
  count = local.create_vpc ? length(var.availability_zones) : 0

  subnet_id      = aws_subnet.private[count.index].id
  route_table_id = aws_route_table.private[count.index].id
}

# Outputs
locals {
  private_subnet_ids = local.create_vpc ? aws_subnet.private[*].id : var.private_subnet_ids
  public_subnet_ids = local.create_vpc ? aws_subnet.public[*].id : var.public_subnet_ids
}

# Ensure DNS settings are always applied
resource "aws_vpc_dhcp_options" "this" {
  count = local.create_vpc ? 1 : 0
  domain_name_servers = ["AmazonProvidedDNS", "8.8.8.8"]  # Added Google DNS as backup
  domain_name = "ec2.internal"  # Added domain name for better DNS resolution
  tags = merge(
    var.tags,
    {
      Name = "${var.name}-dhcp-options"
    }
  )
}

resource "aws_vpc_dhcp_options_association" "this" {
  count = local.create_vpc ? 1 : 0
  vpc_id          = local.vpc_id
  dhcp_options_id = aws_vpc_dhcp_options.this[0].id
} 

# ----------------------------
# VPC Flow Logs (CloudWatch)
# ----------------------------

# CloudWatch Log Group for VPC Flow Logs
resource "aws_cloudwatch_log_group" "vpc_flow_logs" {
  count = var.enable_flow_logs ? 1 : 0

  name              = coalesce(var.flow_logs_log_group_name, "/aws/vpc/${var.name}-flow-logs")
  retention_in_days = var.flow_logs_retention_in_days

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-vpc-flow-logs"
    }
  )
}

# IAM trust policy to allow VPC Flow Logs service to assume the role
data "aws_iam_policy_document" "vpc_flow_logs_assume_role" {
  count = var.enable_flow_logs ? 1 : 0

  statement {
    effect = "Allow"

    principals {
      type        = "Service"
      identifiers = ["vpc-flow-logs.amazonaws.com"]
    }

    actions = ["sts:AssumeRole"]
  }
}

# IAM permissions for publishing flow logs to CloudWatch Logs
data "aws_iam_policy_document" "vpc_flow_logs_policy" {
  count = var.enable_flow_logs ? 1 : 0

  statement {
    effect = "Allow"
    actions = [
      "logs:CreateLogStream",
      "logs:PutLogEvents",
      "logs:DescribeLogGroups",
      "logs:DescribeLogStreams"
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role" "vpc_flow_logs" {
  count = var.enable_flow_logs ? 1 : 0

  name               = "${var.name}-vpc-flow-logs-role"
  assume_role_policy = data.aws_iam_policy_document.vpc_flow_logs_assume_role[0].json

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-vpc-flow-logs-role"
    }
  )
}

resource "aws_iam_role_policy" "vpc_flow_logs" {
  count = var.enable_flow_logs ? 1 : 0

  name   = "${var.name}-vpc-flow-logs-policy"
  role   = aws_iam_role.vpc_flow_logs[0].id
  policy = data.aws_iam_policy_document.vpc_flow_logs_policy[0].json
}

# VPC Flow Log resource
resource "aws_flow_log" "this" {
  count = var.enable_flow_logs ? 1 : 0

  vpc_id               = local.vpc_id
  traffic_type         = var.flow_logs_traffic_type
  log_destination_type = "cloud-watch-logs"
  log_group_name       = aws_cloudwatch_log_group.vpc_flow_logs[0].name
  iam_role_arn         = aws_iam_role.vpc_flow_logs[0].arn

  tags = merge(
    var.tags,
    {
      Name = "${var.name}-vpc-flow-logs"
    }
  )
}
