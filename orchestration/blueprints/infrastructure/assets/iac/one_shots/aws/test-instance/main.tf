# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

provider "aws" {
  region = var.region
}

locals {
  pinned_date = "*"
  image_name  = "ubuntu/images/hvm-ssd/ubuntu-jammy-22.04-amd64-server-${local.pinned_date}"
}

data "aws_ami" "gpu" {
  filter {
    name   = "architecture"
    values = ["x86_64"]
  }
  filter {
    name   = "owner-id"
    values = ["099720109477"]
  }
  filter {
    name   = "name"
    values = [local.image_name]
  }
  most_recent = true
}

locals {
  allowed_cidrs = var.allowed_cidrs
  tcp_ports     = [22, 49100, 6443, 8080]
  udp_ports     = [1024]
  resource_tags = merge({
    Name      = var.name
    ManagedBy = "dante"
  }, var.tags)
}



resource "aws_security_group_rule" "tcp" {
  count             = length(local.tcp_ports)
  type              = "ingress"
  from_port         = local.tcp_ports[count.index]
  to_port           = local.tcp_ports[count.index]
  protocol          = "tcp"
  security_group_id = aws_security_group.tcp_ingress.id
  cidr_blocks       = local.allowed_cidrs
}


resource "aws_security_group_rule" "udp" {
  count             = length(local.udp_ports)
  type              = "ingress"
  from_port         = local.udp_ports[count.index]
  to_port           = local.udp_ports[count.index]
  protocol          = "udp"
  security_group_id = aws_security_group.udp_ingress.id
  cidr_blocks       = local.allowed_cidrs
}

resource "aws_security_group_rule" "all_egress" {
  type              = "egress"
  from_port         = 0
  to_port           = 0
  protocol          = "-1"
  security_group_id = aws_security_group.egress.id
  cidr_blocks       = ["0.0.0.0/0"]
}

resource "aws_vpc" "test" {
  cidr_block = "10.0.0.0/16"
  tags       = local.resource_tags
}

resource "aws_security_group" "tcp_ingress" {
  name_prefix = var.name
  vpc_id      = aws_vpc.test.id
  description = "TCP Ingress SG for kit tests"
  tags        = local.resource_tags
}

resource "aws_security_group" "udp_ingress" {
  name_prefix = var.name
  vpc_id      = aws_vpc.test.id
  description = "UDP Ingress SG for kit tests"
  tags        = local.resource_tags
}

resource "aws_security_group" "egress" {
  name_prefix = var.name
  vpc_id      = aws_vpc.test.id
  description = "Egress SG for kit tests"
  tags        = local.resource_tags
}

resource "aws_subnet" "test" {
  vpc_id                  = aws_vpc.test.id
  cidr_block              = "10.0.0.0/24"
  map_public_ip_on_launch = true
  availability_zone       = "${var.region}a"
  tags                    = local.resource_tags
}

resource "aws_route_table_association" "test" {
  subnet_id      = aws_subnet.test.id
  route_table_id = aws_route_table.test.id
}

resource "aws_internet_gateway" "test" {
  vpc_id = aws_vpc.test.id
  tags   = local.resource_tags
}

resource "aws_route_table" "test" {
  vpc_id = aws_vpc.test.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.test.id
  }

  tags = local.resource_tags
}

resource "aws_key_pair" "test" {
  key_name   = var.name
  public_key = var.public_key
  tags       = local.resource_tags
}

data "aws_iam_policy_document" "assume_role" {
  statement {
    effect = "Allow"

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }

    actions = ["sts:AssumeRole"]
  }
}

locals {
  security_group_ids = concat(
    [aws_security_group.tcp_ingress.id],
    [aws_security_group.udp_ingress.id],
    [aws_security_group.egress.id],
  )
}

resource "aws_instance" "test" {
  ami                    = data.aws_ami.gpu.id
  instance_type          = var.instance_type
  vpc_security_group_ids = local.security_group_ids
  subnet_id              = aws_subnet.test.id
  key_name               = aws_key_pair.test.key_name
  root_block_device {
    volume_size = 100
  }
  tags = local.resource_tags
}
