# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# NCP Example tfvars with new node pool structure
# Cluster Settings
cluster_name = "ncp-sim-1"
cluster_version = "1.31"

# Account Settings


# Node Pool Settings
node_pools = {
  "worker" = {
    instance_type    = "m5.2xlarge"
    desired_capacity = 2
    max_capacity     = 3
    min_capacity     = 1
    labels           = {
      "node-type" = "worker"
    }
  },
  "minio" = {
    instance_type    = "m5.2xlarge"
    desired_capacity = 1
    max_capacity     = 2
    min_capacity     = 1
    labels           = {
      "node-type" = "minio"
    }
  },
  "cassandra" = {
    instance_type    = "m5.2xlarge"
    desired_capacity = 1
    max_capacity     = 2
    min_capacity     = 1
    labels           = {
      "node-type" = "cassandra"
    }
  }
}

# AMI
# node_ami_id can be set to override AMI, but auto-lookup is recommended
# node_ami_id = "ami-xxxxxxxx"

# Networking Settings
service_ipv4_cidr = "10.100.0.0/16"

# corpnet vpc
vpc_id = "vpc-00c7e717d2e2f4f35"
# corpnet subnets
subnets = [
  "subnet-0326fe7267640c29d",
  "subnet-0e7c5f0b38ef5bb16",
  "subnet-0d74f2d8d64f42ee9",
  "subnet-05357781016ba10c0"
]
tgw_subnets = [
  "subnet-0e7c5f0b38ef5bb16",
  "subnet-0d74f2d8d64f42ee9"
]

# SSH Key for node access
ssh_public_key = "REPLACE_WITH_SSH_PUBLIC_KEY"

# Environment
environment = "ncp"

# Tags
tags = {
  Environment = "ncp"
  Project     = "nvcf-platform"
  ManagedBy   = "terraform"
} 
