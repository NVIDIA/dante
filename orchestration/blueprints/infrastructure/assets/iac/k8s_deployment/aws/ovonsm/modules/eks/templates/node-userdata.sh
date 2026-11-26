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
 
# Define base labels 
LABELS="eks.amazonaws.com/sourceLaunchTemplateVersion=1" 
echo "DEBUG: Initial Labels: $LABELS" 

# Define base taints (empty initially)
TAINTS=""
echo "DEBUG: Initial Taints: $TAINTS"

# Append labels from CSV while keeping each key=value token unique.
append_unique_labels() {
    local labels_csv="$1"
    local label=""
    IFS=',' read -ra label_arr <<< "$labels_csv"
    for label in "$${label_arr[@]}"; do
        [ -z "$label" ] && continue
        if [[ ",$LABELS," != *",$label,"* ]]; then
            LABELS="$LABELS,$label"
        fi
    done
}

# Support both template inputs:
# - node_labels map (serialized here into key=value CSV)
# - custom_node_labels CSV
NODE_LABELS_FROM_MAP="${join(",", [for k, v in node_labels : format("%s=%s", k, v)])}"
if [ -n "$NODE_LABELS_FROM_MAP" ]; then
    append_unique_labels "$NODE_LABELS_FROM_MAP"
    echo "DEBUG: Added node_labels from map: $NODE_LABELS_FROM_MAP"
fi

CUSTOM_NODE_LABELS="${custom_node_labels}"
if [ -n "$CUSTOM_NODE_LABELS" ]; then
    append_unique_labels "$CUSTOM_NODE_LABELS"
    echo "DEBUG: Added custom_node_labels from configuration: $CUSTOM_NODE_LABELS"
fi

# Add any taints explicitly configured for this node group
CUSTOM_TAINTS="${custom_taints}"
HAS_CUSTOM_TAINTS="false"
if [ -n "$CUSTOM_TAINTS" ]; then
    TAINTS="$CUSTOM_TAINTS"
    HAS_CUSTOM_TAINTS="true"
    echo "DEBUG: Applied custom taints from configuration: $TAINTS"
fi
 
# Add instance type label 
LABELS="$LABELS,node.kubernetes.io/instance-type=$INSTANCE_TYPE" 
echo "DEBUG: After instance type label: $LABELS" 
 
# Add compute capability labels based on instance type 
if [[ "$INSTANCE_TYPE" =~ ^[a-z][0-9]+[a-z]*\. ]]; then 
    FAMILY=$(echo "$INSTANCE_TYPE" | cut -d'.' -f1) 
    echo "DEBUG: Instance Family: $FAMILY" 
    echo "DEBUG: Checking if $FAMILY matches GPU patterns (g* or p*)"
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
            echo "DEBUG: Matched GPU family (g* or p*) - adding GPU taint"
            LABELS="$LABELS,node.kubernetes.io/instance-family=accelerated-computing"
            # Keep legacy behavior only when users did not provide explicit taints.
            if [ "$HAS_CUSTOM_TAINTS" != "true" ]; then
                GPU_TAINT="nvidia.com/gpu=present:NoSchedule"
                if [[ ",$TAINTS," != *",$GPU_TAINT,"* ]]; then
                    TAINTS=$([ -n "$TAINTS" ] && echo "$TAINTS,$GPU_TAINT" || echo "$GPU_TAINT")
                fi
                echo "DEBUG: Ensured GPU taint for GPU instance family: $TAINTS"
            else
                echo "DEBUG: Skipping GPU auto-taint because custom taints are set"
            fi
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
if [ -n "$NODE_TYPE" ] && [ "$NODE_TYPE" != "None" ] && [ "$NODE_TYPE" != "null" ]; then 
    LABELS="$LABELS,node-type=$NODE_TYPE" 
    echo "DEBUG: Added node-type label: $LABELS" 
else
    echo "DEBUG: Skipping NodeType tag label (empty/None/null): $NODE_TYPE"
fi 
 
# Get GPU label from instance tags using AWS CLI 
GPU_LABEL=$(aws ec2 describe-tags --filters "Name=resource-id,Values=$INSTANCE_ID" "Name=key,Values=nvidia.com/gpu" --query 'Tags[0].Value' --output text 2>/dev/null || echo "") 
if [ -n "$GPU_LABEL" ] && [ "$GPU_LABEL" != "None" ] && [ "$GPU_LABEL" != "null" ]; then 
    LABELS="$LABELS,nvidia.com/gpu=$GPU_LABEL" 
    echo "DEBUG: Added GPU label: $LABELS"
    
    # Add GPU taint from runtime detection only when no custom taints are provided.
    if [ "$HAS_CUSTOM_TAINTS" != "true" ]; then
        if [ -z "$TAINTS" ]; then
            TAINTS="nvidia.com/gpu=present:NoSchedule"
            echo "DEBUG: Added GPU taint based on GPU tag: $TAINTS"
        elif [[ ",$TAINTS," != *",nvidia.com/gpu=present:NoSchedule,"* ]]; then
            TAINTS="$TAINTS,nvidia.com/gpu=present:NoSchedule"
            echo "DEBUG: Appended GPU taint based on GPU tag: $TAINTS"
        fi
    else
        echo "DEBUG: Skipping GPU auto-taint from tag because custom taints are set"
    fi
fi 

# Setup local NVMe storage for GPU instances
echo "DEBUG: Checking for local NVMe storage setup"
if [[ "$INSTANCE_TYPE" =~ ^(g6e\.16xlarge|g5\.16xlarge|g4dn\.16xlarge|p4d\.24xlarge|p3dn\.24xlarge) ]]; then
    echo "DEBUG: Instance type $INSTANCE_TYPE supports local NVMe storage"
    
    # Auto-detect the largest NVMe device (instance store, not EBS)
    # Look for NVMe devices larger than 100GB to avoid EBS volumes
    echo "DEBUG: Scanning for NVMe devices..."
    lsblk -dnb -o NAME,SIZE,TYPE | while read name size type; do
        if [[ "$type" == "disk" && "$name" =~ nvme.*n[0-9]+$ ]]; then
            size_gb=$((size / 1024 / 1024 / 1024))
            echo "DEBUG: Found NVMe device /dev/$name with size $${size_gb}GB"
        fi
    done
    
    # Find the largest NVMe device over 100GB
    NVME_DEVICE=$(lsblk -dnb -o NAME,SIZE,TYPE | awk '$3=="disk" && $1 ~ /nvme.*n[0-9]+$/ && $2 > 100*1024*1024*1024 {print "/dev/"$1; size=$2} END {if(size) print "/dev/" substr($0, 1, index($0, " ")-1)}' | head -1)
    
    # Alternative method if the above doesn't work
    if [ -z "$NVME_DEVICE" ]; then
        echo "DEBUG: Trying alternative detection method..."
        for device in /dev/nvme*n1; do
            if [ -b "$device" ]; then
                size=$(lsblk -dnb -o SIZE "$device" 2>/dev/null)
                if [ -n "$size" ] && [ "$size" -gt $((100 * 1024 * 1024 * 1024)) ]; then
                    NVME_DEVICE="$device"
                    echo "DEBUG: Found large NVMe device: $device ($$(($size / 1024 / 1024 / 1024))GB)"
                    break
                fi
            fi
        done
    fi
    
    if [ -n "$NVME_DEVICE" ]; then
        echo "DEBUG: Selected NVMe device: $NVME_DEVICE"
        nvme_size=$(lsblk -dnb -o SIZE "$NVME_DEVICE" 2>/dev/null)
        if [ -n "$nvme_size" ]; then
            echo "DEBUG: NVMe device size: $$(($nvme_size / 1024 / 1024 / 1024))GB"
        fi
    else
        echo "WARNING: No suitable NVMe device found (>100GB). Available devices:"
        lsblk -d -o NAME,SIZE,TYPE | grep nvme || echo "No NVMe devices found"
    fi
    
    # Wait for the selected NVMe device to be available
    if [ -n "$NVME_DEVICE" ]; then
        for i in {1..30}; do
            if [ -b "$NVME_DEVICE" ]; then
                echo "DEBUG: NVMe device $NVME_DEVICE found and ready"
                break
            fi
            echo "DEBUG: Waiting for NVMe device $NVME_DEVICE (attempt $i/30)"
            sleep 2
        done
    fi
    
    if [ -n "$NVME_DEVICE" ] && [ -b "$NVME_DEVICE" ]; then
        # Check if device is already formatted
        if ! blkid "$NVME_DEVICE" > /dev/null 2>&1; then
            echo "DEBUG: Formatting NVMe device $NVME_DEVICE with ext4"
            mkfs.ext4 -F "$NVME_DEVICE"
        else
            echo "DEBUG: NVMe device $NVME_DEVICE is already formatted"
        fi
        
        # Create mount point and mount the NVMe storage
        NVME_MOUNT_POINT="/mnt/local-nvme"
        mkdir -p "$NVME_MOUNT_POINT"
        echo "DEBUG: Mounting NVMe device to $NVME_MOUNT_POINT"
        mount "$NVME_DEVICE" "$NVME_MOUNT_POINT"
        
        # Create container storage directory
        CONTAINER_STORAGE_DIR="$NVME_MOUNT_POINT/container-storage"
        mkdir -p "$CONTAINER_STORAGE_DIR"
        echo "DEBUG: Created container storage directory at $CONTAINER_STORAGE_DIR"
        
        # Set proper permissions
        chmod 755 "$CONTAINER_STORAGE_DIR"
        
        # Add to fstab for persistence (though instance store is ephemeral)
        echo "$NVME_DEVICE $NVME_MOUNT_POINT ext4 defaults,nofail 0 2" >> /etc/fstab
        
        # Create symbolic link for easy access
        ln -sf "$CONTAINER_STORAGE_DIR" /kit-data
        
        # Redirect containerd storage to NVMe device to avoid disk pressure
        echo "DEBUG: Setting up containerd storage redirection to NVMe"
        CONTAINERD_NVME_DIR="$NVME_MOUNT_POINT/containerd"
        mkdir -p "$CONTAINERD_NVME_DIR"
        chmod 755 "$CONTAINERD_NVME_DIR"
        
        # Stop containerd if it's running (before EKS bootstrap)
        if systemctl is-active --quiet containerd; then
            echo "DEBUG: Stopping containerd to relocate storage"
            systemctl stop containerd
        fi
        
        # Move existing containerd data if it exists
        if [ -d "/var/lib/containerd" ] && [ "$(ls -A /var/lib/containerd 2>/dev/null)" ]; then
            echo "DEBUG: Moving existing containerd data to NVMe storage"
            mv /var/lib/containerd/* "$CONTAINERD_NVME_DIR/" 2>/dev/null || true
        fi
        
        # Create the containerd directory if it doesn't exist
        mkdir -p /var/lib/containerd
        
        # Bind mount the NVMe containerd directory to /var/lib/containerd
        echo "DEBUG: Bind mounting NVMe containerd storage to /var/lib/containerd"
        mount --bind "$CONTAINERD_NVME_DIR" /var/lib/containerd
        
        # Add bind mount to fstab for persistence
        echo "$CONTAINERD_NVME_DIR /var/lib/containerd none bind,nofail 0 0" >> /etc/fstab
        
        echo "DEBUG: Local NVMe storage setup completed"
        echo "DEBUG: Available space on NVMe: $(df -h $NVME_MOUNT_POINT | tail -1 | awk '{print $4}')"
        
        # Add a label to indicate local storage availability
        LABELS="$LABELS,node.kubernetes.io/local-storage=true"
        echo "DEBUG: Added local storage label: $LABELS"
    else
        echo "WARNING: No suitable NVMe device found or device not available after waiting"
        echo "DEBUG: Available block devices:"
        lsblk -d -o NAME,SIZE,TYPE
    fi
else
    echo "DEBUG: Instance type $INSTANCE_TYPE does not support local NVMe storage"
fi

# Build kubelet extra args
KUBELET_EXTRA_ARGS="--node-labels=$LABELS"

# Add taints if any are defined
if [ -n "$TAINTS" ]; then
    KUBELET_EXTRA_ARGS="$KUBELET_EXTRA_ARGS --register-with-taints=$TAINTS"
    echo "DEBUG: Added taints to kubelet args: $TAINTS"
fi

echo "DEBUG: Final kubelet extra args: $KUBELET_EXTRA_ARGS"
 
# Use the EKS bootstrap script 
echo "DEBUG: Starting EKS bootstrap with labels: $LABELS and taints: $TAINTS" 
/etc/eks/bootstrap.sh ${cluster_name} \
  --b64-cluster-ca ${cluster_certificate_authority_data} \
  --apiserver-endpoint ${cluster_endpoint} \
  --dns-cluster-ip ${dns_cluster_ip} \
  --container-runtime containerd \
  --container-runtime-endpoint unix:///run/containerd/containerd.sock \
  --kubelet-extra-args "$KUBELET_EXTRA_ARGS"
