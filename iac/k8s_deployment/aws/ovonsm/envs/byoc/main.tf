# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

locals {
  # Apply optional instance type overrides 
  effective_node_pools = {
    for name, pool in var.node_pools : name => merge(
      pool,
      {
        instance_type = (
          name == "compute" && var.compute_instance_type_override != null ? var.compute_instance_type_override :
          name == "gpu" && var.gpu_instance_type_override != null ? var.gpu_instance_type_override :
          pool.instance_type
        )
        desired_capacity = (
          name == "compute" && var.compute_instance_count_override != null ? var.compute_instance_count_override :
          name == "gpu" && var.gpu_instance_count_override != null ? var.gpu_instance_count_override :
          pool.desired_capacity
        )
        max_capacity = (
          name == "compute" && var.compute_instance_count_override != null ? var.compute_instance_count_override :
          name == "gpu" && var.gpu_instance_count_override != null ? var.gpu_instance_count_override :
          pool.max_capacity
        )
        min_capacity = (
          name == "compute" && var.compute_instance_count_override != null ? var.compute_instance_count_override :
          name == "gpu" && var.gpu_instance_count_override != null ? var.gpu_instance_count_override :
          pool.min_capacity
        )
      }
    )
  }

  # Transform node pools from old format to new format
  transformed_node_pools = {
    for name, pool in local.effective_node_pools : name => {
      desired_capacity               = pool.desired_capacity
      min_capacity                   = pool.min_capacity
      max_capacity                   = pool.max_capacity
      instance_type                  = pool.instance_type
      capacity_reservation_group_arn = try(pool.capacity_reservation_group_arn, null)
      labels                         = pool.labels
      taints                         = pool.taints
    }
  }

  s3_buckets_effective = coalesce(var.s3_buckets, {
    data = {
      bucket_name        = var.s3_bucket_name
      versioning_enabled = true
      encryption_enabled = true
      public_access_block = {
        block_public_acls       = true
        block_public_policy     = true
        ignore_public_acls      = true
        restrict_public_buckets = true
      }
      tags = {
        Purpose = "avsim-asset-storage"
      }
    }
  })
}

module "eks" {
  source = "../../modules/eks"

  project_name = var.project_name
  environment  = var.environment
  cluster_name = var.cluster_name
  region       = var.region

  # VPC Configuration
  vpc_id                  = var.vpc_id
  vpc_cidr                = var.vpc_cidr
  availability_zones      = var.availability_zones
  node_availability_zones = var.node_availability_zones
  private_subnet_cidrs    = var.private_subnet_cidrs
  public_subnet_cidrs     = var.public_subnet_cidrs
  subnets                 = var.subnets

  # Node Configuration
  node_pools                = local.effective_node_pools
  node_ami_id               = var.node_ami_id
  ssh_public_key            = var.ssh_public_key
  node_root_volume_size     = var.node_root_volume_size
  gpu_node_root_volume_size = var.gpu_node_root_volume_size

  # Cluster Configuration
  kubernetes_version = var.cluster_version
  service_ipv4_cidr  = var.service_ipv4_cidr
  dns_cluster_ip     = var.dns_cluster_ip

  # Security Configuration
  cluster_security_config = {
    enable_private_endpoint = true
    enable_public_endpoint  = true
    allowed_cidr_blocks     = ["0.0.0.0/0"]
  }

  enable_cloudwatch_observability = var.enable_cloudwatch_observability
  enable_lls_vm_operator_policy   = var.enable_lls_vm_operator_policy
  lls_allow_passrole_on_node_role = var.lls_allow_passrole_on_node_role
  cloudwatch_addon_version        = var.cloudwatch_addon_version
  enable_ebs_csi_driver           = var.enable_ebs_csi_driver
  enable_flow_logs                = var.enable_flow_logs

  # RPVM Node Group Configuration
  enable_rpvm_nodes                = var.enable_rpvm_nodes
  rpvm_node_group_instance_type    = var.rpvm_node_group_instance_type
  rpvm_node_group_desired_capacity = var.rpvm_node_group_desired_capacity
  rpvm_node_group_min_capacity     = var.rpvm_node_group_min_capacity
  rpvm_node_group_max_capacity     = var.rpvm_node_group_max_capacity
  rpvm_node_root_volume_size       = var.rpvm_node_root_volume_size

  # Auto-Scaling Configuration
  enable_autoscaling               = var.enable_autoscaling
  autoscaling_cooldown_period      = var.autoscaling_cooldown_period
  autoscaling_polling_interval     = var.autoscaling_polling_interval
  gpu_autoscaling_enabled          = var.gpu_autoscaling_enabled
  gpu_autoscaling_min_nodes        = var.gpu_autoscaling_min_nodes
  gpu_autoscaling_max_nodes        = var.gpu_autoscaling_max_nodes
  compute_autoscaling_enabled      = var.compute_autoscaling_enabled
  compute_autoscaling_min_nodes    = var.compute_autoscaling_min_nodes
  compute_autoscaling_max_nodes    = var.compute_autoscaling_max_nodes
  enable_spot_instances            = var.enable_spot_instances
  spot_instance_percentage         = var.spot_instance_percentage
  autoscaling_metrics              = var.autoscaling_metrics
  enable_predictive_scaling        = var.enable_predictive_scaling
  predictive_scaling_forecast_days = var.predictive_scaling_forecast_days
  autoscaling_notification_topic   = var.autoscaling_notification_topic
  enable_autoscaling_alerts        = var.enable_autoscaling_alerts
  autoscaling_scale_up_threshold   = var.autoscaling_scale_up_threshold
  autoscaling_scale_down_threshold = var.autoscaling_scale_down_threshold

  tags = merge(var.tags, {
    Environment = var.environment
    Project     = var.project_name
  })
}

module "kubernetes" {
  source = "../../modules/kubernetes"

  project_name       = var.cluster_name
  environment        = var.environment
  kubernetes_version = var.cluster_version

  # EKS cluster outputs
  cluster_endpoint                   = module.eks.cluster_endpoint
  cluster_certificate_authority_data = module.eks.cluster_certificate_authority_data
  cluster_name                       = module.eks.cluster_name

  # Required network configuration
  network_config = {
    vpc_cidr             = var.vpc_cidr
    availability_zones   = var.availability_zones
    private_subnet_cidrs = var.private_subnet_cidrs
    public_subnet_cidrs  = var.public_subnet_cidrs
  }

  # Add the missing required arguments
  region            = var.region
  vpc_id            = var.vpc_id
  service_ipv4_cidr = var.service_ipv4_cidr

  # Node pools configuration
  node_pools = {
    for name, pool in local.effective_node_pools : name => {
      desired_size   = pool.desired_capacity
      min_size       = pool.min_capacity
      max_size       = pool.max_capacity
      instance_types = [pool.instance_type]
      disk_size      = 50
      labels         = pool.labels
      taints         = try(pool.taints, [])
    }
  }

  # Security configuration
  cluster_security_config = {
    enable_private_endpoint = true
    enable_public_endpoint  = true
    allowed_cidr_blocks     = ["10.0.0.0/8"] # Allow access from corpnet
  }

  # Tags
  tags = var.tags
}

module "s3" {
  count = var.create_s3_buckets ? 1 : 0

  source = "../../modules/s3"

  project_name = var.project_name
  environment  = var.environment
  region       = var.region
  buckets      = local.s3_buckets_effective

  tags = merge(var.tags, {
    Environment = var.environment
    Project     = var.project_name
  })
}

module "lls_nlb" {
  count = var.deploy_lls_nlb ? 1 : 0

  source = "../../modules/lls"

  cluster_name   = var.cluster_name
  resource_owner = lookup(var.tags, "Owner", "unknown")
  vpc_id         = module.eks.vpc_id
  subnet_ids     = module.eks.public_subnet_ids
  listener_port  = var.lls_nlb_listener_port
  region         = var.region

  tags = merge(var.tags, {
    Environment = var.environment
    Project     = var.project_name
  })
}

module "storage" {
  count = var.storage.enabled ? 1 : 0

  source = "../../modules/storage"

  cluster_name      = var.cluster_name
  oidc_provider_arn = module.eks.oidc_provider_arn
  oidc_provider_url = module.eks.oidc_provider_url

  namespace            = var.storage.namespace
  service_account_name = var.storage.service_account_name

  access_role_max_session_duration = var.storage.access_role_max_session_duration
  external_id                      = var.storage.external_id
  s3_bucket_arns                   = var.storage.s3_bucket_arns

  tags = merge(var.tags, {
    Environment = var.environment
    Project     = var.project_name
  })
}

module "notifications" {
  # Create module when either S3 bucket or notifications are needed
  count = (var.notifications.create_s3_bucket || var.notifications.notifications_enabled) ? 1 : 0

  source = "../../modules/notifications"

  cluster_name           = var.cluster_name
  create_s3_bucket       = var.notifications.create_s3_bucket
  notifications_enabled  = var.notifications.notifications_enabled
  existing_sns_topic_arn = var.notifications.existing_sns_topic_arn
  bucket_name_prefix     = var.notifications.bucket_name_prefix

  tags = merge(var.tags, {
    Environment = var.environment
    Project     = var.project_name
  })
}
