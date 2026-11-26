# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

terraform {
  required_version = ">= 1.0.0"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 4.0"
    }
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.0"
    }
    null = {
      source  = "hashicorp/null"
      version = "~> 3.0"
    }
    time = {
      source  = "hashicorp/time"
      version = "~> 0.9"
    }
  }
}

provider "aws" {
  region = var.region
}

locals {
  cluster_name    = var.cluster_name != null ? var.cluster_name : var.project_name
  cluster_version = var.kubernetes_version
  ssh_key_name    = var.ssh_public_key != null ? aws_key_pair.node_key[0].key_name : aws_key_pair.generated_key[0].key_name
  # Use only private subnets for node groups to ensure better security
  subnet_ids = var.vpc_id != null ? var.subnets : module.vpc.private_subnet_ids
  # Use all subnets for the EKS control plane to allow both private and public access
  control_plane_subnet_ids = var.vpc_id != null ? var.subnets : concat(module.vpc.private_subnet_ids, module.vpc.public_subnet_ids)
  # Use provided DNS cluster IP or calculate from service CIDR
  dns_cluster_ip = var.dns_cluster_ip != null ? var.dns_cluster_ip : cidrhost(var.service_ipv4_cidr, 10)
}

data "aws_subnet" "node" {
  for_each = var.vpc_id != null ? toset(local.subnet_ids) : toset([])
  id       = each.value
}

# VPC Module
module "vpc" {
  source = "../vpc"

  project_name = var.project_name
  environment  = var.environment
  name         = local.cluster_name
  vpc_id       = var.vpc_id

  # Only pass these variables if creating a new VPC
  vpc_cidr             = var.vpc_id == null ? var.vpc_cidr : null
  availability_zones   = var.vpc_id == null ? var.availability_zones : null
  private_subnet_cidrs = var.vpc_id == null ? var.private_subnet_cidrs : null
  public_subnet_cidrs  = var.vpc_id == null ? var.public_subnet_cidrs : null

  # Use subnets for existing VPC
  private_subnet_ids  = var.vpc_id != null ? var.subnets : []
  public_subnet_ids   = var.vpc_id != null ? var.subnets : []
  create_nat_gateways = var.create_nat_gateways

  # Networking/Logging
  enable_flow_logs = var.enable_flow_logs

  tags = var.tags
}

# Get subnet IDs filtered by availability zones
data "aws_subnets" "filtered" {
  filter {
    name   = "vpc-id"
    values = [var.vpc_id != null ? var.vpc_id : module.vpc.vpc_id]
  }

  filter {
    name   = "availability-zone"
    values = var.node_availability_zones != null ? var.node_availability_zones : ["*"]
  }
}

locals {
  # Use filtered subnets if node_availability_zones is specified, otherwise use all subnets
  filtered_node_subnet_ids = var.node_availability_zones != null ? data.aws_subnets.filtered.ids : local.subnet_ids
  node_subnet_ids_by_az = var.vpc_id != null ? {
    for subnet_id, subnet in data.aws_subnet.node :
    subnet.availability_zone => subnet_id...
    } : {
    for subnet in module.vpc.private_subnets_with_azs :
    subnet.availability_zone => subnet.subnet_id...
  }
  node_pool_capacity_reservation_group_arns = {
    for name, pool in var.node_pools :
    name => try(pool.capacity_reservation_group_arn, null)
    if try(pool.capacity_reservation_group_arn, null) != null
  }
  node_pool_subnet_ids = {
    for name, pool in var.node_pools :
    name => local.filtered_node_subnet_ids
  }
}

# Create AWS key pair from the provided public key
resource "aws_key_pair" "node_key" {
  count      = var.ssh_public_key != null ? 1 : 0
  key_name   = "${local.cluster_name}-key"
  public_key = var.ssh_public_key
}

# Generate SSH key if not provided
resource "tls_private_key" "generated_key" {
  count     = var.ssh_public_key == null ? 1 : 0
  algorithm = "RSA"
  rsa_bits  = 4096
}

resource "aws_key_pair" "generated_key" {
  count      = var.ssh_public_key == null ? 1 : 0
  key_name   = "${local.cluster_name}-generated-key"
  public_key = tls_private_key.generated_key[0].public_key_openssh
}

resource "local_file" "generated_key" {
  count           = var.ssh_public_key == null ? 1 : 0
  content         = tls_private_key.generated_key[0].private_key_pem
  filename        = "${path.module}/generated_key.pem"
  file_permission = "0600"
}

# EKS Cluster
resource "aws_eks_cluster" "main" {
  name     = local.cluster_name
  version  = local.cluster_version
  role_arn = aws_iam_role.eks_cluster.arn

  vpc_config {
    subnet_ids              = local.control_plane_subnet_ids
    endpoint_private_access = true
    endpoint_public_access  = true
    security_group_ids      = [aws_security_group.eks_cluster.id]
  }

  kubernetes_network_config {
    service_ipv4_cidr = var.service_ipv4_cidr
  }

  enabled_cluster_log_types = ["api", "audit", "authenticator", "controllerManager", "scheduler"]

  tags = merge(var.tags, {
    Name = local.cluster_name
  })

  depends_on = [
    aws_iam_role_policy_attachment.eks_cluster_policy,
    aws_iam_role_policy_attachment.eks_service_policy
  ]
}

# Wait for cluster to be fully ready before allowing Kubernetes resources
# Checks: cluster status via AWS API (ACTIVE), then actual API endpoint reachability
resource "null_resource" "wait_for_cluster_dns" {
  depends_on = [aws_eks_cluster.main]

  provisioner "local-exec" {
    command = "bash ${path.module}/scripts/wait-for-dns.sh"
    environment = {
      CLUSTER_ENDPOINT = aws_eks_cluster.main.endpoint
      CLUSTER_NAME     = local.cluster_name
      AWS_REGION       = var.region
      MAX_RETRIES      = "30" # 30 retries
      RETRY_INTERVAL   = "10" # 10 seconds between retries = 5 minutes max
    }
  }

  triggers = {
    cluster_endpoint = aws_eks_cluster.main.endpoint
  }
}

# Node Launch Templates
resource "aws_launch_template" "node" {
  for_each = var.node_pools

  name_prefix   = "${local.cluster_name}-${each.key}-"
  image_id      = var.node_ami_id != null ? var.node_ami_id : data.aws_ami.eks_optimized.id
  instance_type = each.value.instance_type
  key_name      = local.ssh_key_name

  network_interfaces {
    associate_public_ip_address = false
    security_groups             = [aws_security_group.eks_nodes.id]
  }

  iam_instance_profile {
    name = aws_iam_instance_profile.eks_node.name
  }

  dynamic "capacity_reservation_specification" {
    for_each = lookup(local.node_pool_capacity_reservation_group_arns, each.key, null) != null ? [local.node_pool_capacity_reservation_group_arns[each.key]] : []
    content {
      capacity_reservation_target {
        capacity_reservation_resource_group_arn = capacity_reservation_specification.value
      }
    }
  }

  # Enforce IMDSv2 for enhanced security
  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2 # Allow containers/pods to access IMDS
    instance_metadata_tags      = "disabled"
  }

  user_data = base64encode(templatefile("${path.module}/templates/node-userdata.sh", {
    cluster_name                       = local.cluster_name
    aws_region                         = var.region
    cluster_endpoint                   = aws_eks_cluster.main.endpoint
    cluster_certificate_authority_data = aws_eks_cluster.main.certificate_authority[0].data
    dns_cluster_ip                     = local.dns_cluster_ip
    node_labels                        = each.value.labels
    custom_node_labels                 = join(",", [for k, v in each.value.labels : "${k}=${v}"])
    custom_taints                      = join(",", [for taint in try(each.value.taints, []) : "${taint.key}=${taint.value}:${taint.effect}"])
  }))

  block_device_mappings {
    device_name = "/dev/sda1"
    ebs {
      volume_size           = startswith(each.value.instance_type, "g") ? var.gpu_node_root_volume_size : var.node_root_volume_size
      volume_type           = "gp3"
      delete_on_termination = true
      encrypted             = true
    }
  }

  tag_specifications {
    resource_type = "instance"
    tags = merge(var.tags, {
      Name                                          = "${local.cluster_name}-${each.key}"
      "eks.amazonaws.com/cluster"                   = local.cluster_name
      "kubernetes.io/cluster/${local.cluster_name}" = "owned"
      "NodeType"                                    = each.value.labels["node-type"]
    }, each.value.labels)
  }
}

# Node Auto Scaling Groups
resource "aws_autoscaling_group" "node" {
  for_each = var.node_pools

  name                = "${local.cluster_name}-${each.key}"
  desired_capacity    = each.value.desired_capacity
  max_size            = each.value.max_capacity
  min_size            = each.value.min_capacity
  target_group_arns   = []
  vpc_zone_identifier = local.node_pool_subnet_ids[each.key]
  force_delete        = true

  launch_template {
    id      = aws_launch_template.node[each.key].id
    version = "$Latest"
  }

  tag {
    key                 = "Name"
    value               = "${local.cluster_name}-${each.key}"
    propagate_at_launch = true
  }

  tag {
    key                 = "Environment"
    value               = "production"
    propagate_at_launch = true
  }

  tag {
    key                 = "kubernetes.io/cluster/${local.cluster_name}"
    value               = "owned"
    propagate_at_launch = true
  }

  # Add custom labels as tags
  dynamic "tag" {
    for_each = each.value.labels
    content {
      key                 = tag.key
      value               = tag.value
      propagate_at_launch = true
    }
  }

  depends_on = [aws_eks_cluster.main]

  lifecycle {
    create_before_destroy = true
    precondition {
      condition     = length(local.node_pool_subnet_ids[each.key]) > 0
      error_message = "No private subnets are available for this node group."
    }
  }
}

# GPU Node Launch Template
resource "aws_launch_template" "gpu_node" {
  count         = var.enable_gpu_nodes ? 1 : 0
  name_prefix   = "${local.cluster_name}-gpu-node-"
  image_id      = var.gpu_node_ami_id != null ? var.gpu_node_ami_id : data.aws_ami.eks_optimized.id
  instance_type = var.gpu_node_group_instance_type
  key_name      = local.ssh_key_name

  network_interfaces {
    associate_public_ip_address = false
    security_groups             = [aws_security_group.eks_nodes.id]
  }

  iam_instance_profile {
    name = aws_iam_instance_profile.eks_node.name
  }

  dynamic "capacity_reservation_specification" {
    for_each = lookup(local.node_pool_capacity_reservation_group_arns, "gpu", null) != null ? [local.node_pool_capacity_reservation_group_arns["gpu"]] : []
    content {
      capacity_reservation_target {
        capacity_reservation_resource_group_arn = capacity_reservation_specification.value
      }
    }
  }

  # Enforce IMDSv2 for enhanced security
  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 2 # Allow containers/pods to access IMDS
    instance_metadata_tags      = "disabled"
  }

  user_data = base64encode(templatefile("${path.module}/templates/node-userdata.sh", {
    cluster_name                       = local.cluster_name
    aws_region                         = var.region
    cluster_endpoint                   = aws_eks_cluster.main.endpoint
    cluster_certificate_authority_data = aws_eks_cluster.main.certificate_authority[0].data
    dns_cluster_ip                     = local.dns_cluster_ip
    node_labels                        = {}
    custom_node_labels                 = ""
    custom_taints                      = ""
  }))

  block_device_mappings {
    device_name = "/dev/sda1"
    ebs {
      volume_size           = var.gpu_node_root_volume_size
      volume_type           = "gp3"
      delete_on_termination = true
      encrypted             = true
    }
  }

  tag_specifications {
    resource_type = "instance"
    tags = merge(var.tags, {
      Name                                          = "${local.cluster_name}-gpu-node"
      "eks.amazonaws.com/cluster"                   = local.cluster_name
      "kubernetes.io/cluster/${local.cluster_name}" = "owned"
      "nvidia.com/gpu"                              = "true"
    })
  }
}

# GPU Node Auto Scaling Group
resource "aws_autoscaling_group" "gpu_node" {
  count               = var.enable_gpu_nodes ? 1 : 0
  name                = "${local.cluster_name}-gpu-node"
  desired_capacity    = var.gpu_node_group_desired_capacity
  max_size            = var.gpu_node_group_max_capacity
  min_size            = var.gpu_node_group_min_capacity
  target_group_arns   = []
  vpc_zone_identifier = lookup(local.node_pool_subnet_ids, "gpu", local.filtered_node_subnet_ids)
  force_delete        = true

  launch_template {
    id      = aws_launch_template.gpu_node[0].id
    version = "$Latest"
  }

  tag {
    key                 = "Name"
    value               = "${local.cluster_name}-gpu-node"
    propagate_at_launch = true
  }

  tag {
    key                 = "Environment"
    value               = "production"
    propagate_at_launch = true
  }

  tag {
    key                 = "kubernetes.io/cluster/${local.cluster_name}"
    value               = "owned"
    propagate_at_launch = true
  }

  tag {
    key                 = "nvidia.com/gpu"
    value               = "true"
    propagate_at_launch = true
  }

  tag {
    key                 = "node.kubernetes.io/instance-type"
    value               = var.gpu_node_group_instance_type
    propagate_at_launch = true
  }

  depends_on = [aws_eks_cluster.main]

  lifecycle {
    create_before_destroy = true
  }
}

# Get latest EKS-optimized AMI
data "aws_ami" "eks_optimized" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["ubuntu-eks/k8s_${local.cluster_version}/images/hvm-ssd/ubuntu-${var.ubuntu_flavor}-${var.ubuntu_version}-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }

  filter {
    name   = "state"
    values = ["available"]
  }

  filter {
    name   = "image-type"
    values = ["machine"]
  }

  filter {
    name   = "is-public"
    values = ["true"]
  }
}

# AWS Recommended EKS AMIs via SSM Parameter Store (per region & k8s version)
#[removed] SSM AMI lookups (deploy role lacks ssm:GetParameter)

# IAM Instance Profile for nodes
resource "aws_iam_instance_profile" "eks_node" {
  name = "${local.cluster_name}-node-instance-profile"
  role = aws_iam_role.eks_node.name
}

# IAM Roles and Policies
resource "aws_iam_role" "eks_cluster" {
  name = "${local.cluster_name}-eks-cluster-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "eks.amazonaws.com"
        }
      }
    ]
  })

  tags = var.tags
}

# Node IAM Role
resource "aws_iam_role" "eks_node" {
  name = "${local.cluster_name}-eks-node-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "ec2.amazonaws.com"
        }
      }
    ]
  })

  tags = var.tags
}

# Get current AWS account ID
data "aws_caller_identity" "current" {}

# Attach required policies to cluster role
resource "aws_iam_role_policy_attachment" "eks_cluster_policy" {
  policy_arn = "arn:aws:iam::aws:policy/AmazonEKSClusterPolicy"
  role       = aws_iam_role.eks_cluster.name
}

resource "aws_iam_role_policy_attachment" "eks_service_policy" {
  policy_arn = "arn:aws:iam::aws:policy/AmazonEKSServicePolicy"
  role       = aws_iam_role.eks_cluster.name
}

# Node IAM Policy Attachments
resource "aws_iam_role_policy_attachment" "eks_worker_node_policy" {
  policy_arn = "arn:aws:iam::aws:policy/AmazonEKSWorkerNodePolicy"
  role       = aws_iam_role.eks_node.name
}

resource "aws_iam_role_policy_attachment" "eks_cni_policy" {
  policy_arn = "arn:aws:iam::aws:policy/AmazonEKS_CNI_Policy"
  role       = aws_iam_role.eks_node.name
}

resource "aws_iam_role_policy_attachment" "ecr_read_only" {
  policy_arn = "arn:aws:iam::aws:policy/AmazonEC2ContainerRegistryReadOnly"
  role       = aws_iam_role.eks_node.name
}

# OIDC Provider for EKS
resource "aws_iam_openid_connect_provider" "cluster" {
  client_id_list  = ["sts.amazonaws.com"]
  thumbprint_list = ["9e99a48a9960b14926bb7f3b02e22da2b0ab7280"]
  url             = aws_eks_cluster.main.identity[0].oidc[0].issuer

  tags = var.tags
}

# AWS VPC CNI Addon
resource "aws_eks_addon" "vpc_cni" {
  cluster_name      = aws_eks_cluster.main.name
  addon_name        = "vpc-cni"
  resolve_conflicts = "OVERWRITE" # deprecated in AWS provider >= 5
  #resolve_conflicts_on_create = "OVERWRITE" # added in AWS provider >= 5
  #resolve_conflicts_on_update = "OVERWRITE" # added in AWS provider >= 5
  #addon_version = "v1.18.1-eksbuild.3"      # pin specific version

  configuration_values = jsonencode({
    env = {
      ENABLE_PREFIX_DELEGATION = "true" # enable prefix delegation for higher IP capacity
      WARM_IP_TARGET           = "8"    # keep 8 free IPs available
      MINIMUM_IP_TARGET        = "32"   # WORKAROUND: VPC CNI bug - force pre-allocation of 32 IPs
      # at startup to avoid IP exhaustion after pod recovery
      # See: pods fail with "failed to allocate sandbox" when
      # IPAMD incorrectly reports "is datastore pool low = false"
    }
  })

  depends_on = [aws_eks_cluster.main]
}


# # Update CoreDNS configuration
# resource "kubernetes_config_map" "coredns" {
#   metadata {
#     name      = "coredns"
#     namespace = "kube-system"
#   }
# 
#   data = {
#     Corefile = <<-EOT
#       .:53 {
#           errors
#           health
#           kubernetes cluster.local in-addr.arpa ip6.arpa {
#              pods insecure
#              upstream
#              fallthrough in-addr.arpa ip6.arpa
#           }
#           prometheus :9153
#           forward . /etc/resolv.conf
#           cache 30
#           loop
#           reload
#           loadbalance
#       }
#     EOT
#   }
# 
#   depends_on = [aws_eks_cluster.main]
# }
# 
# # Update CoreDNS deployment to use the new config
# resource "kubernetes_deployment" "coredns" {
#   metadata {
#     name      = "coredns"
#     namespace = "kube-system"
#   }
# 
#   spec {
#     replicas = 2
# 
#     selector {
#       match_labels = {
#         k8s-app = "kube-dns"
#       }
#     }
# 
#     template {
#       metadata {
#         labels = {
#           k8s-app = "kube-dns"
#         }
#       }
# 
#       spec {
#         container {
#           name  = "coredns"
#           image = "602401143452.dkr.ecr.${var.region}.amazonaws.com/eks/coredns:v1.8.7"
#           args  = ["-conf", "/etc/coredns/Corefile"]
# 
#           port {
#             name           = "dns"
#             container_port = 53
#             protocol       = "UDP"
#           }
# 
#           port {
#             name           = "dns-tcp"
#             container_port = 53
#             protocol       = "TCP"
#           }
# 
#           port {
#             name           = "metrics"
#             container_port = 9153
#             protocol       = "TCP"
#           }
# 
#           volume_mount {
#             name       = "config-volume"
#             mount_path = "/etc/coredns"
#             read_only  = true
#           }
# 
#           liveness_probe {
#             http_get {
#               path = "/health"
#               port = 8080
#             }
#             initial_delay_seconds = 60
#             timeout_seconds      = 5
#           }
# 
#           readiness_probe {
#             http_get {
#               path = "/ready"
#               port = 8181
#             }
#             initial_delay_seconds = 30
#             timeout_seconds      = 5
#           }
#         }
# 
#         volume {
#           name = "config-volume"
#           config_map {
#             name = kubernetes_config_map.coredns.metadata[0].name
#           }
#         }
#       }
#     }
#   }
# 
#   depends_on = [kubernetes_config_map.coredns]
# }
