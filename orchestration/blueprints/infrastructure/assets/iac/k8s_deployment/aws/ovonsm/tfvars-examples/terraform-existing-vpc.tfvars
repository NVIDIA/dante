# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Example tfvars for using existing VPC and subnets with new node pool structure
# Cluster Settings
cluster_name = "eks-cluster-name"
cluster_version = "1.31"
region = "us-west-2"
environment = "byoc"



# Node Pool Settings
node_pools = {
  "compute" = {
    instance_type    = "m5.2xlarge"
    desired_capacity = 2
    max_capacity     = 3
    min_capacity     = 1
    labels           = {
      "node-type" = "compute"
    }
  },
  "gpu" = {
    #instance_type   = "g6e.16xlarge"  # L40S
    instance_type    = "g4dn.xlarge"  # T4
    desired_capacity = 1
    max_capacity     = 2
    min_capacity     = 1
    labels           = {
      "node-type" = "gpu"
      "nvidia.com/gpu" = "true"
    }
  }
}

# Root Volume Sizes (optional - defaults to 20GB for regular nodes and 100GB for GPU nodes)
# node_root_volume_size = 50        # Size in GB for regular nodes
# gpu_node_root_volume_size = 200   # Size in GB for GPU nodes

# AMI
node_ami_id = "ami-0bc9e5f6e68a2ea03"

# Networking Settings
service_ipv4_cidr = "172.20.0.0/16"  # Updated to match DNS cluster IP range
dns_cluster_ip = "172.20.0.10"     # DNS cluster IP for existing VPC

# VPC Configuration - Using existing VPC
vpc_id = "vpc-00c7e717d2e2f4f35"  # Replace with your VPC ID

# Subnet Configuration - Using existing subnets
subnets = [
  "subnet-0326fe7267640c29d",
  "subnet-0e7c5f0b38ef5bb16",
  "subnet-0d74f2d8d64f42ee9",
  "subnet-05357781016ba10c0"
]

# Transit Gateway Subnets (if needed)
tgw_subnets = [
  "subnet-0e7c5f0b38ef5bb16",
  "subnet-0d74f2d8d64f42ee9"
]

# SSH Key for node access
ssh_public_key = "REPLACE_WITH_SSH_PUBLIC_KEY"

# Tags
tags = {
  Environment = "byoc"
  Project     = "nvcf"
  ManagedBy   = "terraform"
} 
