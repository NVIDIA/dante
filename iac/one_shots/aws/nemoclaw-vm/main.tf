# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

terraform {
  required_providers {
    aws = {
      source = "hashicorp/aws"
    }
    time = {
      source = "hashicorp/time"
    }
  }
}

provider "aws" {
  region = var.region
}

resource "time_static" "vm_name_suffix" {}

locals {
  discover_gpu_ami = var.ami_id == ""
}

# Resolve the GPU DLAMI with ec2:DescribeImages rather than the public SSM
# parameter (/aws/service/deeplearning/...), so principals without
# ssm:GetParameter can still provision.
data "aws_ami" "gpu" {
  count       = local.discover_gpu_ami ? 1 : 0
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = [var.gpu_ami_name_filter]
  }

  filter {
    name   = "state"
    values = ["available"]
  }

  dynamic "filter" {
    for_each = var.ami_architecture == "" ? [] : [var.ami_architecture]
    content {
      name   = "architecture"
      values = [filter.value]
    }
  }
}

locals {
  gpu_ami_id = local.discover_gpu_ami ? data.aws_ami.gpu[0].id : var.ami_id
}

# Discover which AZs actually offer instance_type so the subnet isn't pinned to a
# single hardcoded zone (GPU capacity is highly AZ-specific). Uses
# ec2:DescribeInstanceTypeOfferings.
data "aws_ec2_instance_type_offerings" "gpu" {
  count         = var.availability_zone == "" ? 1 : 0
  location_type = "availability-zone"

  filter {
    name   = "instance-type"
    values = [var.instance_type]
  }
}

locals {
  offered_azs = var.availability_zone == "" ? sort(data.aws_ec2_instance_type_offerings.gpu[0].locations) : []
  subnet_az   = var.availability_zone != "" ? var.availability_zone : (length(local.offered_azs) > 0 ? local.offered_azs[0] : "${var.region}a")
}

locals {
  allowed_cidrs               = var.allowed_cidrs == null ? local.default_allowed_cidrs : var.allowed_cidrs
  tcp_ports                   = distinct(var.ingress_tcp_ports)
  associate_public_ip_address = tobool(var.associate_public_ip_address)
  enable_ssm                  = tobool(var.enable_ssm)
  create_ssm_vpc_endpoints    = tobool(var.create_ssm_vpc_endpoints)
  create_nat_gateway          = tobool(var.create_nat_gateway)
  manage_private_network      = tobool(var.manage_private_network)
  use_private_subnet          = !local.associate_public_ip_address
  # Always discover the shared private subnet/route table when using a private
  # subnet in an existing shared VPC, so a private network leaked by a prior
  # hard-killed run (whose after_script destroy never ran) is reused instead of
  # conflicting on the fixed private_subnet_cidr. Mirrors the create-once,
  # then-discover behavior already used for the shared public subnet.
  discover_private_network = local.use_private_subnet && length(data.aws_vpcs.shared.ids) > 0
  timestamp_suffix         = formatdate("YYYYMMDDhhmmss", time_static.vm_name_suffix.rfc3339)
  vm_name                  = "${var.name}-${local.timestamp_suffix}"
  resource_tags = merge(var.tags, {
    Name      = local.vm_name
    ManagedBy = "dante"
  })
  shared_vpc_name          = "nemoclaw-shared-vpc"
  shared_subnet_name       = "nemoclaw-shared-public-subnet"
  private_subnet_name      = "nemoclaw-shared-private-subnet"
  private_route_table_name = "nemoclaw-shared-private-route-table"
  shared_network_tags = {
    ManagedBy     = "dante"
    service       = "nemoclaw"
    network_scope = "shared"
  }
}

data "aws_vpcs" "shared" {
  tags = merge(local.shared_network_tags, {
    Name = local.shared_vpc_name
  })
}

resource "aws_vpc" "shared" {
  count                = length(data.aws_vpcs.shared.ids) == 0 ? 1 : 0
  cidr_block           = "10.0.0.0/16"
  enable_dns_support   = true
  enable_dns_hostnames = true
  tags = merge(local.shared_network_tags, {
    Name = local.shared_vpc_name
  })
}

data "aws_vpc" "shared" {
  count = length(data.aws_vpcs.shared.ids) > 0 ? 1 : 0
  id    = data.aws_vpcs.shared.ids[0]
}

locals {
  shared_vpc_id              = length(data.aws_vpcs.shared.ids) > 0 ? data.aws_vpcs.shared.ids[0] : aws_vpc.shared[0].id
  shared_vpc_cidr_block      = length(data.aws_vpcs.shared.ids) > 0 ? data.aws_vpc.shared[0].cidr_block : aws_vpc.shared[0].cidr_block
  existing_shared_subnet_ids = try(data.aws_subnets.shared[0].ids, [])
}

data "aws_subnets" "shared" {
  count = length(data.aws_vpcs.shared.ids) > 0 ? 1 : 0

  filter {
    name   = "vpc-id"
    values = [local.shared_vpc_id]
  }

  tags = {
    Name          = local.shared_subnet_name
    network_scope = "shared"
  }
}

data "aws_subnets" "private" {
  count = local.discover_private_network ? 1 : 0

  filter {
    name   = "vpc-id"
    values = [local.shared_vpc_id]
  }

  tags = merge(local.shared_network_tags, {
    Name          = local.private_subnet_name
    network_scope = "private"
  })
}

data "aws_route_tables" "private" {
  count  = local.discover_private_network ? 1 : 0
  vpc_id = local.shared_vpc_id

  tags = merge(local.shared_network_tags, {
    Name          = local.private_route_table_name
    network_scope = "private"
  })
}

resource "aws_subnet" "shared" {
  count                   = length(data.aws_vpcs.shared.ids) == 0 || length(local.existing_shared_subnet_ids) == 0 ? 1 : 0
  vpc_id                  = local.shared_vpc_id
  cidr_block              = "10.0.0.0/24"
  map_public_ip_on_launch = true
  availability_zone       = local.subnet_az
  tags = merge(local.shared_network_tags, {
    Name = local.shared_subnet_name
  })
}

locals {
  shared_subnet_id                        = length(data.aws_vpcs.shared.ids) > 0 && length(local.existing_shared_subnet_ids) > 0 ? local.existing_shared_subnet_ids[0] : aws_subnet.shared[0].id
  shared_default_route_table_id           = length(data.aws_vpcs.shared.ids) > 0 ? data.aws_vpc.shared[0].main_route_table_id : aws_vpc.shared[0].default_route_table_id
  existing_private_subnet_ids             = local.discover_private_network ? try(data.aws_subnets.private[0].ids, []) : []
  existing_private_route_table_ids        = local.discover_private_network ? try(data.aws_route_tables.private[0].ids, []) : []
  ambiguous_private_subnet_discovery      = local.use_private_subnet && length(local.existing_private_subnet_ids) > 1
  ambiguous_private_route_table_discovery = local.use_private_subnet && length(local.existing_private_route_table_ids) > 1
  existing_private_subnet_id              = length(local.existing_private_subnet_ids) == 1 ? local.existing_private_subnet_ids[0] : null
  existing_private_route_table_id         = length(local.existing_private_route_table_ids) == 1 ? local.existing_private_route_table_ids[0] : null
  # Create the private subnet/route table only when managing the private network
  # AND no shared one already exists; otherwise reuse the discovered (possibly
  # leaked) resources so we never collide on the fixed private_subnet_cidr.
  create_private_subnet         = local.use_private_subnet && local.manage_private_network && local.existing_private_subnet_id == null
  create_private_route_table    = local.use_private_subnet && local.manage_private_network && local.existing_private_route_table_id == null
  private_subnet_available      = local.create_private_subnet || local.existing_private_subnet_id != null
  private_route_table_available = local.create_private_route_table || local.existing_private_route_table_id != null
  private_subnet_id             = local.use_private_subnet ? (local.create_private_subnet ? aws_subnet.private[0].id : local.existing_private_subnet_id) : null
  private_route_table_id        = local.use_private_subnet ? (local.create_private_route_table ? aws_route_table.private[0].id : local.existing_private_route_table_id) : null
  # Only associate the subnet with the route table when we just created the
  # private network here, or when explicitly discovering it (manage=false).
  # Reusing an already-associated leaked subnet+route table must not attempt a
  # second association (Resource.AlreadyAssociated).
  associate_private_network = local.use_private_subnet && local.private_subnet_available && local.private_route_table_available && !(local.manage_private_network && !local.create_private_route_table)
}

resource "aws_subnet" "private" {
  count                   = local.create_private_subnet ? 1 : 0
  vpc_id                  = local.shared_vpc_id
  cidr_block              = var.private_subnet_cidr
  map_public_ip_on_launch = false
  availability_zone       = local.subnet_az
  tags = merge(local.shared_network_tags, {
    Name          = local.private_subnet_name
    network_scope = "private"
  })
}

locals {
  instance_subnet_id = local.use_private_subnet ? local.private_subnet_id : local.shared_subnet_id
}

resource "aws_internet_gateway" "shared" {
  count  = length(data.aws_vpcs.shared.ids) == 0 ? 1 : 0
  vpc_id = local.shared_vpc_id
  tags = merge(local.shared_network_tags, {
    Name = "nemoclaw-shared-igw"
  })
}

resource "aws_default_route_table" "shared" {
  count                  = length(data.aws_vpcs.shared.ids) == 0 ? 1 : 0
  default_route_table_id = local.shared_default_route_table_id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.shared[0].id
  }

  tags = merge(local.shared_network_tags, {
    Name = "nemoclaw-shared-main-route-table"
  })
}

resource "aws_eip" "nat" {
  count  = local.create_private_route_table && local.create_nat_gateway ? 1 : 0
  domain = "vpc"

  tags = merge(local.resource_tags, {
    Name = "${local.vm_name}-nat"
  })
}

resource "aws_nat_gateway" "private_egress" {
  count         = local.create_private_route_table && local.create_nat_gateway ? 1 : 0
  allocation_id = aws_eip.nat[0].id
  subnet_id     = local.shared_subnet_id

  tags = merge(local.resource_tags, {
    Name = "${local.vm_name}-private-egress"
  })
}

resource "aws_route_table" "private" {
  count  = local.create_private_route_table ? 1 : 0
  vpc_id = local.shared_vpc_id

  tags = merge(local.shared_network_tags, {
    Name          = local.private_route_table_name
    network_scope = "private"
  })
}

resource "aws_route" "private_nat" {
  count                  = local.create_private_route_table && local.create_nat_gateway ? 1 : 0
  route_table_id         = local.private_route_table_id
  destination_cidr_block = "0.0.0.0/0"
  nat_gateway_id         = aws_nat_gateway.private_egress[0].id
}

resource "aws_route_table_association" "private" {
  count          = local.associate_private_network ? 1 : 0
  subnet_id      = local.private_subnet_id
  route_table_id = local.private_route_table_id
}

resource "aws_security_group" "nemoclaw" {
  name_prefix = "${local.vm_name}-"
  vpc_id      = local.shared_vpc_id
  description = "Ingress for SSH, NemoClaw, OpenClaw, inference providers, and Dante tooling"

  dynamic "ingress" {
    for_each = local.tcp_ports
    content {
      from_port   = ingress.value
      to_port     = ingress.value
      protocol    = "tcp"
      cidr_blocks = local.allowed_cidrs
    }
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = local.resource_tags
}

resource "aws_security_group" "ssm_endpoints" {
  count       = local.create_ssm_vpc_endpoints ? 1 : 0
  name_prefix = "${local.vm_name}-ssm-endpoints-"
  vpc_id      = local.shared_vpc_id
  description = "Private SSM endpoint access for NemoClaw VM"

  ingress {
    from_port       = 443
    to_port         = 443
    protocol        = "tcp"
    security_groups = [aws_security_group.nemoclaw.id]
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = [local.shared_vpc_cidr_block]
  }

  tags = merge(local.resource_tags, {
    Name = "${local.vm_name}-ssm-endpoints"
  })
}

locals {
  ssm_endpoint_services = toset(["ssm", "ssmmessages", "ec2messages"])
}

resource "aws_vpc_endpoint" "ssm" {
  for_each = local.create_ssm_vpc_endpoints ? local.ssm_endpoint_services : toset([])

  vpc_id              = local.shared_vpc_id
  service_name        = "com.amazonaws.${var.region}.${each.key}"
  vpc_endpoint_type   = "Interface"
  subnet_ids          = [local.instance_subnet_id]
  security_group_ids  = [aws_security_group.ssm_endpoints[0].id]
  private_dns_enabled = true

  tags = merge(local.resource_tags, {
    Name = "${local.vm_name}-${each.key}-endpoint"
  })
}

resource "aws_key_pair" "test" {
  key_name   = local.vm_name
  public_key = var.public_key
  tags       = local.resource_tags
}

resource "aws_iam_role" "ssm" {
  count = local.enable_ssm && var.iam_instance_profile_name == "" ? 1 : 0
  name  = "${local.vm_name}-ssm"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect = "Allow"
        Principal = {
          Service = "ec2.amazonaws.com"
        }
        Action = "sts:AssumeRole"
      }
    ]
  })

  tags = local.resource_tags
}

resource "aws_iam_role_policy_attachment" "ssm_managed_instance_core" {
  count      = local.enable_ssm && var.iam_instance_profile_name == "" ? 1 : 0
  role       = aws_iam_role.ssm[0].name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "ssm" {
  count = local.enable_ssm && var.iam_instance_profile_name == "" ? 1 : 0
  name  = "${local.vm_name}-ssm"
  role  = aws_iam_role.ssm[0].name

  tags = local.resource_tags
}

locals {
  instance_profile_name = local.enable_ssm ? (var.iam_instance_profile_name != "" ? var.iam_instance_profile_name : aws_iam_instance_profile.ssm[0].name) : null
}

resource "aws_instance" "test" {
  ami                         = local.gpu_ami_id
  instance_type               = var.instance_type
  vpc_security_group_ids      = [aws_security_group.nemoclaw.id]
  subnet_id                   = local.instance_subnet_id
  key_name                    = aws_key_pair.test.key_name
  associate_public_ip_address = local.associate_public_ip_address
  iam_instance_profile        = local.instance_profile_name

  metadata_options {
    http_tokens = "required"
  }

  root_block_device {
    volume_size = var.root_volume_size
    encrypted   = true
  }

  lifecycle {
    precondition {
      condition     = !local.ambiguous_private_subnet_discovery
      error_message = "Expected at most one matching private subnet. Refine NemoClaw private subnet tags to avoid ambiguous selection."
    }

    precondition {
      condition     = !local.ambiguous_private_route_table_discovery
      error_message = "Expected at most one matching private route table. Refine NemoClaw private route table tags to avoid ambiguous selection."
    }

    precondition {
      condition     = !(local.use_private_subnet && !local.manage_private_network && (!local.private_subnet_available || !local.private_route_table_available))
      error_message = "manage_private_network=false requires exactly one matching private subnet and private route table. Refine NemoClaw private network tags or let this module manage the private network."
    }

    precondition {
      condition     = !(local.use_private_subnet && local.create_private_route_table && !local.create_nat_gateway)
      error_message = "A newly created private subnet for the NemoClaw VM requires create_nat_gateway=true, otherwise the instance has no outbound egress."
    }
  }

  tags = local.resource_tags
}
