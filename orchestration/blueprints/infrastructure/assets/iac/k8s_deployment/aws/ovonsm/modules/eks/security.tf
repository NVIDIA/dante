# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

# Security Groups for EKS Cluster
# This file defines the security groups and rules needed for EKS cluster and node communication.
# It includes:
# - Cluster security group for the EKS control plane
# - Node security group for worker nodes
# - Rules for cluster-node communication
# - Rules for VPC access to nodes

locals {
  vpc_id = var.vpc_id != null ? var.vpc_id : module.vpc.vpc_id
}

# EKS Cluster Security Group
resource "aws_security_group" "eks_cluster" {
  name_prefix = "${local.cluster_name}-cluster-"
  vpc_id      = local.vpc_id
  description = "Security group for EKS cluster"

  ingress {
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["10.0.0.0/8"]
    description = "Allow NV Corp network access on Kubernetes control plane"
  }

  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = merge(var.tags, {
    Name = "${local.cluster_name}-cluster"
  })
}

# EKS Node Security Group
resource "aws_security_group" "eks_nodes" {
  name_prefix = "${local.cluster_name}-node-"
  vpc_id      = local.vpc_id
  description = "Security group for EKS nodes"

  # Allow all inbound traffic from EKS cluster (required for Kubernetes)
  ingress {
    from_port       = 0
    to_port         = 0
    protocol        = "-1"
    security_groups = [aws_security_group.eks_cluster.id]
    description     = "Allow all inbound traffic from EKS cluster"
  }

  # Allow all internal traffic between nodes
  ingress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    self        = true
    description = "Allow all internal traffic between nodes"
  }

  # SSH access from NV Corp network
  ingress {
    from_port   = 22
    to_port     = 22
    protocol    = "tcp"
    cidr_blocks = ["10.0.0.0/8"]
    description = "Allow SSH access from NV Corp network"
  }

  # Allow necessary node-to-node communication
  ingress {
    from_port   = 10250 # kubelet port
    to_port     = 10250
    protocol    = "tcp"
    self        = true
    description = "Allow kubelet communication between nodes"
  }

  ingress {
    from_port   = 10255 # kubelet read-only port
    to_port     = 10255
    protocol    = "tcp"
    self        = true
    description = "Allow kubelet read-only access between nodes"
  }

  # Allow health check endpoint for node-to-node communication
  ingress {
    from_port   = 8000
    to_port     = 8000
    protocol    = "tcp"
    self        = true
    description = "Allow health check endpoint communication between nodes"
  }

  # DNS rules with specific CIDRs
  ingress {
    from_port   = 53
    to_port     = 53
    protocol    = "udp"
    cidr_blocks = [var.vpc_cidr, "100.65.0.0/16"]
    description = "Allow DNS UDP traffic from VPC CIDR and EKS internal network"
  }

  ingress {
    from_port   = 53
    to_port     = 53
    protocol    = "tcp"
    cidr_blocks = [var.vpc_cidr, "100.65.0.0/16"]
    description = "Allow DNS TCP traffic from VPC CIDR and EKS internal network"
  }

  # Metrics-server access
  ingress {
    from_port   = 10251
    to_port     = 10251
    protocol    = "tcp"
    cidr_blocks = ["10.0.0.0/8"]
    description = "Allow metrics-server access from VPC CIDR"
  }

  # Allow specific ports from VPC CIDR
  ingress {
    from_port   = 10250 # kubelet
    to_port     = 10250
    protocol    = "tcp"
    cidr_blocks = [var.vpc_cidr]
    description = "Allow kubelet access from VPC CIDR"
  }

  ingress {
    from_port   = 30000 # NodePort range start
    to_port     = 32767 # NodePort range end
    protocol    = "tcp"
    cidr_blocks = [var.vpc_cidr]
    description = "Allow NodePort access from VPC CIDR"
  }

  ingress {
    from_port   = 30000 # NodePort range start
    to_port     = 32767 # NodePort range end
    protocol    = "udp"
    cidr_blocks = [var.vpc_cidr]
    description = "Allow NodePort UDP access from VPC CIDR"
  }

  # Single egress rule to allow all outbound traffic
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow all outbound traffic"
  }

  # GXCache ports
  ingress {
    from_port   = 8888
    to_port     = 8890
    protocol    = "tcp"
    self        = true
    description = "Allow GXCache data traffic"
  }

  ingress {
    from_port   = 9900
    to_port     = 9900
    protocol    = "tcp"
    self        = true
    description = "Allow GXCache control traffic"
  }

  # GXCache ports set 2
  ingress {
    from_port   = 7496
    to_port     = 7496
    protocol    = "tcp"
    self        = true
    description = "Allow GXCache cluster gossip"
  }

  ingress {
    from_port   = 8896
    to_port     = 8898
    protocol    = "tcp"
    self        = true
    description = "Allow GXCache cluster data"
  }

  # CIFS traffic for shared storage
  ingress {
    from_port   = 445
    to_port     = 445
    protocol    = "tcp"
    self        = true
    description = "Allow CIFS for shared storage"
  }

  # DDCS ports
  ingress {
    from_port   = 3010
    to_port     = 3010
    protocol    = "tcp"
    self        = true
    description = "Allow DDCS main service port"
  }

  ingress {
    from_port   = 3051
    to_port     = 3051
    protocol    = "tcp"
    self        = true
    description = "Allow DDCS metrics port"
  }

  # UCC ports
  ingress {
    from_port   = 14128
    to_port     = 14128
    protocol    = "tcp"
    self        = true
    description = "Allow UCC main service port"
  }

  ingress {
    from_port   = 9145
    to_port     = 9145
    protocol    = "tcp"
    self        = true
    description = "Allow UCC metrics port"
  }

  ingress {
    from_port   = 13129
    to_port     = 13129
    protocol    = "tcp"
    self        = true
    description = "Allow UCC health check port"
  }

  # RabbitMQ ports
  ingress {
    from_port   = 4369
    to_port     = 4369
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ epmd"
  }

  ingress {
    from_port   = 5672
    to_port     = 5672
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ AMQP"
  }

  ingress {
    from_port   = 15672
    to_port     = 15672
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ Management"
  }

  ingress {
    from_port   = 25672
    to_port     = 25672
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ inter-node"
  }

  ingress {
    from_port   = 5552
    to_port     = 5552
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ Stream"
  }

  ingress {
    from_port   = 9419
    to_port     = 9419
    protocol    = "tcp"
    self        = true
    description = "Allow RabbitMQ"
  }

  # Etcd ports
  ingress {
    from_port   = 2379
    to_port     = 2380
    protocol    = "tcp"
    self        = true
    description = "Allow Etcd client and peer communication"
  }

  # NVCF and Render Worker ports
  ingress {
    from_port   = 50051
    to_port     = 50051
    protocol    = "tcp"
    self        = true
    description = "Allow NVCF and Render Worker communication"
  }

  # Storage Service ports
  ingress {
    from_port   = 50001
    to_port     = 50001
    protocol    = "tcp"
    self        = true
    description = "Allow Storage Service communication"
  }

  ingress {
    from_port   = 8002
    to_port     = 8002
    protocol    = "tcp"
    self        = true
    description = "Allow Storage Service communication"
  }

  # OTLP Collector ports
  ingress {
    from_port   = 4317
    to_port     = 4317
    protocol    = "tcp"
    self        = true
    description = "Allow OTLP gRPC metrics and logs export"
  }

  ingress {
    from_port   = 4318
    to_port     = 4318
    protocol    = "tcp"
    self        = true
    description = "Allow OTLP HTTP metrics and logs export"
  }

  tags = merge(var.tags, {
    Name = "${local.cluster_name}-node"
  })
}

# Security group rules for cluster-node communication
resource "aws_security_group_rule" "cluster_ingress_node_https" {
  type                     = "ingress"
  description              = "Allow nodes to communicate with cluster API server"
  from_port                = 443
  to_port                  = 443
  protocol                 = "tcp"
  security_group_id        = aws_security_group.eks_cluster.id
  source_security_group_id = aws_security_group.eks_nodes.id
}

resource "aws_security_group_rule" "node_ingress_cluster_https" {
  type                     = "ingress"
  description              = "Allow cluster API server to communicate with nodes"
  from_port                = 443
  to_port                  = 443
  protocol                 = "tcp"
  security_group_id        = aws_security_group.eks_nodes.id
  source_security_group_id = aws_security_group.eks_cluster.id
}

resource "aws_security_group_rule" "cluster_ingress_node_kubelet" {
  type                     = "ingress"
  description              = "Allow cluster API server to communicate with node kubelet"
  from_port                = 10250
  to_port                  = 10250
  protocol                 = "tcp"
  security_group_id        = aws_security_group.eks_cluster.id
  source_security_group_id = aws_security_group.eks_nodes.id
}

resource "aws_security_group_rule" "vpc_ingress_node_kubelet" {
  type              = "ingress"
  description       = "Allow VPC to communicate with node kubelet"
  from_port         = 10250
  to_port           = 10250
  protocol          = "tcp"
  security_group_id = aws_security_group.eks_nodes.id
  cidr_blocks       = ["10.0.0.0/8"]
}

# RP (Remote Play) Security Group
# This security group is used for Remote Play/RPVM functionality
# Allows UDP ingress from anywhere for streaming traffic
resource "aws_security_group" "rp" {
  name_prefix = "${local.cluster_name}-rp-"
  vpc_id      = local.vpc_id
  description = "Security group for Remote Play UDP traffic"

  # Allow UDP ingress from anywhere (for Remote Play streaming)
  ingress {
    from_port   = 0
    to_port     = 65535
    protocol    = "udp"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow UDP traffic from anywhere for Remote Play streaming"
  }

  # Allow all outbound traffic
  egress {
    from_port   = 0
    to_port     = 0
    protocol    = "-1"
    cidr_blocks = ["0.0.0.0/0"]
    description = "Allow all outbound traffic"
  }

  tags = merge(var.tags, {
    Name = "${local.cluster_name}-rp"
  })
}

# Allow port 5004 ingress on node security group from RP security group
resource "aws_security_group_rule" "node_ingress_rp_5004" {
  type                     = "ingress"
  description              = "Allow port 5004 ingress from RP security group for Remote Play"
  from_port                = 5004
  to_port                  = 5004
  protocol                 = "udp"
  security_group_id        = aws_security_group.eks_nodes.id
  source_security_group_id = aws_security_group.rp.id
}
