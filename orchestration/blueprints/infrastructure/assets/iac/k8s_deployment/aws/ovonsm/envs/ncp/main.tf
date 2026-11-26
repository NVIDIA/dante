# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

module "eks" {
  source = "../../modules/eks"

  # AWS Provider Configuration
  region  = var.region
  aws_profile = "default"

  # Base Module Variables
  project_name = var.cluster_name
  environment  = var.environment
  kubernetes_version = var.cluster_version

  # Node Pools
  node_pools = {
    for name, pool in var.node_pools : name => {
      desired_size    = pool.desired_capacity
      min_size       = pool.min_capacity
      max_size       = pool.max_capacity
      instance_types = [pool.instance_type]
      labels         = merge(pool.labels, {
        "node-type" = name
      })
    }
  }

  # GPU Node Configuration
  enable_gpu_nodes = var.enable_gpu_nodes
  gpu_node_group_instance_type = var.gpu_node_group_instance_type
  gpu_node_group_desired_capacity = var.gpu_node_group_desired_capacity
  gpu_node_group_max_capacity = var.gpu_node_group_max_capacity
  gpu_node_group_min_capacity = var.gpu_node_group_min_capacity

  # Cluster Security Configuration
  cluster_security_config = {
    enable_private_endpoint = false
    enable_public_endpoint  = true
  }

  # AWS-specific Infrastructure Variables
  subnets = var.subnets
  tgw_subnets = var.subnets  # Using the same subnets for TGW
  vpc_id     = var.vpc_id
  ssh_public_key = var.ssh_public_key
  service_ipv4_cidr = var.service_ipv4_cidr
  vpc_cidr = var.vpc_cidr
  availability_zones = var.availability_zones
  private_subnet_cidrs = var.private_subnet_cidrs
  public_subnet_cidrs = var.public_subnet_cidrs
  cluster_name = var.cluster_name

  # LLS Configuration
  enable_lls_vm_operator_policy    = var.enable_lls_vm_operator_policy
  lls_allow_passrole_on_node_role = var.lls_allow_passrole_on_node_role

  # Tags
  tags = merge(
    var.tags,
    {
      Environment = var.environment
      ManagedBy   = "terraform"
    }
  )
}

module "kubernetes" {
  source = "../../modules/kubernetes"

  project_name = var.cluster_name
  environment  = var.environment
  kubernetes_version = var.cluster_version
  
  # EKS cluster outputs
  cluster_endpoint = module.eks.cluster_endpoint
  cluster_certificate_authority_data = module.eks.cluster_certificate_authority_data
  cluster_name = module.eks.cluster_name
  
  # Required network configuration
  network_config = {
    vpc_cidr             = "10.0.0.0/16"  # Default value
    availability_zones   = ["us-west-2a", "us-west-2b", "us-west-2c"]  # Default value
    private_subnet_cidrs = ["10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"]  # Default value
    public_subnet_cidrs  = ["10.0.101.0/24", "10.0.102.0/24", "10.0.103.0/24"]  # Default value
  }

  # Add the missing required arguments
  region = var.region
  vpc_id = var.vpc_id
  service_ipv4_cidr = var.service_ipv4_cidr

  # Node pools configuration
  node_pools = {
    for name, pool in var.node_pools : name => {
      desired_size    = pool.desired_capacity
      min_size       = pool.min_capacity
      max_size       = pool.max_capacity
      instance_types = [pool.instance_type]
      labels         = merge(pool.labels, {
        "node-type" = name
      })
    }
  }
  
  # Security configuration
  cluster_security_config = {
    enable_private_endpoint = false
    enable_public_endpoint  = true
  }

  depends_on = [module.eks]
} 
