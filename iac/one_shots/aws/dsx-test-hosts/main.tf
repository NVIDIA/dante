# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

locals {
  architectures = toset([for host in values(var.instances) : host.architecture if host.ami_id == null])
  zones         = sort(distinct([for host in values(var.instances) : host.availability_zone]))
  public_keys   = distinct([for key_path in var.ssh_public_key_paths : trimspace(file(pathexpand(key_path)))])
  host_public_keys = {
    for name, host in var.instances : name => distinct(concat(local.public_keys,
    [for key_path in host.ssh_public_key_paths : trimspace(file(pathexpand(key_path)))]))
  }
}

data "aws_ami" "ubuntu" {
  for_each    = local.architectures
  most_recent = true
  owners      = ["099720109477"]

  filter {
    name   = "architecture"
    values = [each.key]
  }
  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-${each.key == "arm64" ? "arm64" : "amd64"}-server-*"]
  }
  filter {
    name   = "root-device-type"
    values = ["ebs"]
  }
  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

data "aws_ec2_instance_type" "selected" {
  for_each      = toset([for host in values(var.instances) : host.instance_type])
  instance_type = each.key
}

data "aws_ami" "pinned" {
  for_each = { for name, host in var.instances : name => host if host.ami_id != null }

  filter {
    name   = "image-id"
    values = [each.value.ami_id]
  }
}

resource "terraform_data" "configuration" {
  input = var.name

  lifecycle {
    precondition {
      condition     = var.root_volume_throughput <= var.root_volume_iops / 4
      error_message = "gp3 throughput cannot exceed one quarter of provisioned IOPS."
    }
    precondition {
      condition     = length(var.extra_ports) == 0 || length(var.extra_ports_allowed_cidrs) > 0
      error_message = "Opening extra ports requires explicit allowed CIDRs."
    }
    precondition {
      condition     = alltrue([for key in flatten(values(local.host_public_keys)) : can(regex("^(ssh-ed25519|ssh-rsa|ecdsa-sha2-[^ ]+) [A-Za-z0-9+/=]+( .*)?$", key))])
      error_message = "Every selected key must be a single public SSH key line."
    }
  }
}

resource "aws_vpc" "this" {
  cidr_block           = var.vpc_cidr
  enable_dns_hostnames = true
  enable_dns_support   = true
  tags                 = { Name = var.name }
}

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id
  tags   = { Name = var.name }
}

resource "aws_subnet" "public" {
  for_each                = toset(local.zones)
  vpc_id                  = aws_vpc.this.id
  availability_zone       = each.key
  cidr_block              = cidrsubnet(var.vpc_cidr, 8, index(local.zones, each.key))
  map_public_ip_on_launch = true
  tags                    = { Name = "${var.name}-${each.key}" }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id
  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.this.id
  }
  tags = { Name = var.name }
}

resource "aws_route_table_association" "public" {
  for_each       = aws_subnet.public
  subnet_id      = each.value.id
  route_table_id = aws_route_table.public.id
}

resource "aws_security_group" "hosts" {
  name_prefix = "${var.name}-"
  description = "Scoped SSH and explicitly configured test ports"
  vpc_id      = aws_vpc.this.id

  ingress {
    description = "Operator SSH"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = var.ssh_allowed_cidrs
  }

  dynamic "ingress" {
    for_each = var.extra_ports
    content {
      description = "Explicit test port"
      from_port   = ingress.value
      to_port     = ingress.value
      protocol    = "tcp"
      cidr_blocks = var.extra_ports_allowed_cidrs
    }
  }

  egress {
    description = "Package, image and SSM access"
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  lifecycle {
    create_before_destroy = true
  }
  tags = { Name = var.name }
}

# Additional developer ingress is attached only to explicitly selected hosts.
# The shared security group continues to provide the operator's SSH access.
resource "aws_security_group" "developer_ssh" {
  for_each    = { for name, host in var.instances : name => host if length(host.ssh_allowed_cidrs) > 0 }
  name_prefix = "${var.name}-${each.key}-ssh-"
  description = "Explicit developer SSH access for one test host"
  vpc_id      = aws_vpc.this.id

  ingress {
    description = "Assigned developer SSH"
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = each.value.ssh_allowed_cidrs
  }

  lifecycle {
    create_before_destroy = true
  }
  tags = { Name = "${var.name}-${each.key}-ssh" }
}

resource "aws_iam_role" "ssm" {
  count       = var.enable_ssm ? 1 : 0
  name_prefix = "${var.name}-ssm-"
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Action    = "sts:AssumeRole"
      Principal = { Service = "ec2.amazonaws.com" }
    }]
  })
}

data "aws_partition" "current" {}

resource "aws_iam_role_policy_attachment" "ssm" {
  count      = var.enable_ssm ? 1 : 0
  role       = aws_iam_role.ssm[0].name
  policy_arn = "arn:${data.aws_partition.current.partition}:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "ssm" {
  count       = var.enable_ssm ? 1 : 0
  name_prefix = "${var.name}-ssm-"
  role        = aws_iam_role.ssm[0].name
}

resource "aws_instance" "hosts" {
  for_each = var.instances

  timeouts {
    create = "40m"
  }

  ami                         = each.value.ami_id != null ? each.value.ami_id : data.aws_ami.ubuntu[each.value.architecture].id
  instance_type               = each.value.instance_type
  subnet_id                   = aws_subnet.public[each.value.availability_zone].id
  vpc_security_group_ids      = concat([aws_security_group.hosts.id], contains(keys(aws_security_group.developer_ssh), each.key) ? [aws_security_group.developer_ssh[each.key].id] : [])
  iam_instance_profile        = var.enable_ssm ? aws_iam_instance_profile.ssm[0].name : null
  associate_public_ip_address = true
  user_data_replace_on_change = true
  user_data = templatefile("${path.module}/user_data.sh.tftpl", {
    public_keys = local.host_public_keys[each.key]
    enable_ssm  = var.enable_ssm
  })

  # Ordinary aws_instance resources use On-Demand; no Spot interruption policy.
  dynamic "cpu_options" {
    for_each = each.value.nested_virtualization_enabled ? [1] : []
    content {
      core_count            = each.value.cpu_core_count
      threads_per_core      = each.value.threads_per_core
      nested_virtualization = "enabled"
    }
  }

  lifecycle {
    precondition {
      condition     = each.value.ami_id == null ? true : data.aws_ami.pinned[each.key].architecture == each.value.architecture
      error_message = "The pinned AMI architecture must match the configured host architecture."
    }
    precondition {
      condition     = contains(data.aws_ec2_instance_type.selected[each.value.instance_type].supported_architectures, each.value.architecture)
      error_message = "The selected instance type does not support the configured architecture."
    }
    precondition {
      condition     = data.aws_ec2_instance_type.selected[each.value.instance_type].bare_metal || each.value.nested_virtualization_enabled
      error_message = "DANTE VM hosts need bare metal or an explicitly enabled, AWS-supported nested virtualization type."
    }
  }

  root_block_device {
    volume_size           = each.value.root_volume_size
    volume_type           = "gp3"
    encrypted             = true
    iops                  = var.root_volume_iops
    throughput            = var.root_volume_throughput
    delete_on_termination = true
    tags                  = { Name = "${var.name}-${each.key}" }
  }

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1
  }

  tags = { Name = "${var.name}-${each.key}" }
  depends_on = [
    terraform_data.configuration,
    aws_route_table_association.public,
    aws_iam_role_policy_attachment.ssm,
  ]
}

resource "aws_eip" "hosts" {
  for_each = var.instances
  domain   = "vpc"
  instance = aws_instance.hosts[each.key].id
  tags     = { Name = "${var.name}-${each.key}" }

  depends_on = [aws_internet_gateway.this]
}
