// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_storage_classes

// Result represents the result of the deploy-storage-classes task.
type Result struct {
	DefaultStorageClass string `helptext:"The default storage class created by this task (e.g., 'gp3' for AWS, 'microk8s-hostpath' for microk8s)"`
}

// Config defines configuration for deploying custom storage classes.
type Config struct {
	Skip   bool           `yaml:"skip" default:"false" helptext:"If true, skip creating storage classes"`
	Name   string         `yaml:"name" default:"" helptext:"Override the default storage class name (empty uses environment default)"`
	Values map[string]any `yaml:"values" helptext:"Override values for the storage class manifest (merged with defaults)"`

	// AWS-specific configuration
	AWS AWSConfig `yaml:"aws" helptext:"AWS-specific storage class configuration"`
}

// AWSConfig contains AWS-specific storage class configuration.
type AWSConfig struct {
	EBSCSIRolloutTimeoutSeconds int `yaml:"ebs_csi_rollout_timeout_seconds" default:"600" helptext:"Timeout in seconds for EBS CSI driver rollout"`
}
