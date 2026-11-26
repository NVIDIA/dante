// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package azure

type Config struct {
	TenantID       string `yaml:"tenant_id" envconfig:"tenant_id" envalias:"AZURE_TENANT_ID"`
	SubscriptionID string `yaml:"subscription_id" envconfig:"subscription_id" envalias:"AZURE_SUBSCRIPTION_ID"`
	Location       string `yaml:"location" envconfig:"location" envalias:"AZURE_LOCATION"`
	ResourceGroup  string `yaml:"resource_group_name" envconfig:"resource_group" envalias:"AZURE_RESOURCE_GROUP"`
	ClientID       string `yaml:"client_id" envconfig:"client_id" envalias:"AZURE_CLIENT_ID"`
	ClientSecret   string `yaml:"client_secret" envconfig:"client_secret" envalias:"AZURE_CLIENT_SECRET" secret:"true"`
}
