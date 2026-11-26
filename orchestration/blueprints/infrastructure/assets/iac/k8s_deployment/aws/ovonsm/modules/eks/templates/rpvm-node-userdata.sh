#!/bin/bash 
# SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
# SPDX-License-Identifier: Apache-2.0

set -o xtrace 
 
# Get instance type from metadata 
INSTANCE_TYPE=$(curl -s http://169.254.169.254/latest/meta-data/instance-type) 
echo "DEBUG: Instance Type: $INSTANCE_TYPE" 
 
# Get instance ID from metadata 
INSTANCE_ID=$(curl -s http://169.254.169.254/latest/meta-data/instance-id) 
echo "DEBUG: Instance ID: $INSTANCE_ID" 
 
# Define base labels for RPVM node group
LABELS="eks.amazonaws.com/sourceLaunchTemplateVersion=1" 
echo "DEBUG: Initial Labels: $LABELS" 

# Add the critical RPVM taint to prevent regular workloads
TAINTS="node-group=rpvm:NoSchedule"
echo "DEBUG: RPVM Taint: $TAINTS"
 
# Add instance type label 
LABELS="$LABELS,node.kubernetes.io/instance-type=$INSTANCE_TYPE" 
echo "DEBUG: After instance type label: $LABELS" 

# Add node-group=rpvm label
LABELS="$LABELS,node-group=rpvm"
echo "DEBUG: Added node-group=rpvm label"

# Add compute capability labels based on instance type 
if [[ "$INSTANCE_TYPE" =~ ^[a-z][0-9]+[a-z]*\. ]]; then 
    FAMILY=$(echo "$INSTANCE_TYPE" | cut -d'.' -f1) 
    echo "DEBUG: Instance Family: $FAMILY" 
    case "$FAMILY" in 
        m*) 
            echo "DEBUG: Matched general-purpose family (m*)"
            LABELS="$LABELS,node.kubernetes.io/instance-family=general-purpose" 
            ;; 
        c*) 
            echo "DEBUG: Matched compute-optimized family (c*)"
            LABELS="$LABELS,node.kubernetes.io/instance-family=compute-optimized" 
            ;; 
        r*) 
            echo "DEBUG: Matched memory-optimized family (r*)"
            LABELS="$LABELS,node.kubernetes.io/instance-family=memory-optimized" 
            ;; 
        g*|p*) 
            echo "DEBUG: Matched GPU family (g* or p*)"
            LABELS="$LABELS,node.kubernetes.io/instance-family=accelerated-computing"
            # Note: We don't add GPU taint here as RPVM taint takes precedence
            ;; 
        *) 
            echo "DEBUG: Matched unknown family"
            LABELS="$LABELS,node.kubernetes.io/instance-family=unknown" 
            ;; 
    esac 
    echo "DEBUG: After family labels: $LABELS" 
fi 
 
# Get node type from instance tags using AWS CLI 
NODE_TYPE=$(aws ec2 describe-tags --filters "Name=resource-id,Values=$INSTANCE_ID" "Name=key,Values=NodeType" --query 'Tags[0].Value' --output text || echo "") 
if [ -n "$NODE_TYPE" ]; then 
    LABELS="$LABELS,node-type=$NODE_TYPE" 
    echo "DEBUG: Added node-type label: $LABELS" 
fi 

# Build kubelet extra args with labels and RPVM taint
KUBELET_EXTRA_ARGS="--node-labels=$LABELS --register-with-taints=$TAINTS"
echo "DEBUG: Final kubelet extra args: $KUBELET_EXTRA_ARGS"
 
# Use the EKS bootstrap script 
echo "DEBUG: Starting EKS bootstrap for RPVM node with labels: $LABELS and taints: $TAINTS" 
/etc/eks/bootstrap.sh ${cluster_name} \
  --b64-cluster-ca ${cluster_certificate_authority_data} \
  --apiserver-endpoint ${cluster_endpoint} \
  --dns-cluster-ip ${dns_cluster_ip} \
  --container-runtime containerd \
  --container-runtime-endpoint unix:///run/containerd/containerd.sock \
  --kubelet-extra-args "$KUBELET_EXTRA_ARGS"

