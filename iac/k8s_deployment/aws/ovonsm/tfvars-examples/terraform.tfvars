# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# BYOC Example tfvars with new node pool structure
# Cluster Settings
cluster_name    = "eks-cluster-name"
cluster_version = "1.31"
region          = "us-west-2"
environment     = "byoc"



# Node Pool Settings
node_pools = {
  "compute" = {
    instance_type    = "m5.2xlarge"
    desired_capacity = 2
    max_capacity     = 3
    min_capacity     = 1
    labels = {
      "node-type" = "compute"
    }
    taints = []
  },
  "gpu" = {
    #instance_type   = "g6e.16xlarge"  # L40S
    instance_type    = "g4dn.xlarge" # T4
    desired_capacity = 1
    max_capacity     = 2
    min_capacity     = 1
    labels = {
      "node-type"      = "gpu"
      "nvidia.com/gpu" = "true"
    }
    taints = [
      {
        key    = "nvidia.com/gpu"
        value  = "present"
        effect = "NoSchedule"
      }
    ]
  }
}

# Root Volume Sizes (optional - defaults to 20GB for regular nodes and 100GB for GPU nodes)
# node_root_volume_size = 50        # Size in GB for regular nodes
# gpu_node_root_volume_size = 200   # Size in GB for GPU nodes

# AMI
node_ami_id = "ami-0bc9e5f6e68a2ea03"

# Networking Settings
service_ipv4_cidr = "10.0.0.0/16" # Kubernetes service CIDR

# VPC Configuration
vpc_id = null # Set to null to create a new VPC

# VPC CIDR and Subnet Configuration
vpc_cidr           = "10.88.0.0/16" # VPC CIDR block
availability_zones = ["us-west-2a", "us-west-2b", "us-west-2c"]

# Private subnet CIDRs (one per AZ)
private_subnet_cidrs = [
  "10.88.0.0/20",  # us-west-2a
  "10.88.16.0/20", # us-west-2b
  "10.88.32.0/20"  # us-west-2c
]

# Public subnet CIDRs (one per AZ)
public_subnet_cidrs = [
  "10.88.101.0/24", # us-west-2a
  "10.88.102.0/24", # us-west-2b
  "10.88.103.0/24"  # us-west-2c
]

# Create NAT Gateways (one per AZ)
create_nat_gateways = true

# SSH Key for node access (example)
ssh_public_key = "REPLACE_WITH_SSH_PUBLIC_KEY"

# Tags
tags = {
  Environment = "byoc"
  Project     = "nvcf"
  ManagedBy   = "terraform"
}

# Cloudwatch Observatility (disabled by default)
enable_cloudwatch_observability = false
