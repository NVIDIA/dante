// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package csp_diff

type Result struct {
	RawDiff string
}

type EKSConfig struct {
	AWSRegion  string `yaml:"aws_region" default:"us-west-2"`
	UseLBM     bool   `yaml:"use_lbm" default:"false"`
	BaseDomain string `yaml:"base_domain"`
}
type AKSConfig struct {
	Location           string `yaml:"azure_region" default:"eastus"`
	ResourceGroup      string `yaml:"resource_group" default:"rg-aksdante"`
	BaseDomain         string `yaml:"base_domain"`
	ResourceOwnerEmail string `yaml:"resource_owner_email" default:""`
	SubscriptionID     string `yaml:"subscription_id"`
	ClusterName        string `yaml:"cluster_name"`
}

type Config struct {
	ClusterName string `yaml:"cluster_name"`

	ResourceOwnerEmail string `yaml:"resource_owner_email" default:""`

	EKS EKSConfig `yaml:"eks"`

	Skip bool      `yaml:"skip" default:"false"`
	AKS  AKSConfig `yaml:"aks"`
}
