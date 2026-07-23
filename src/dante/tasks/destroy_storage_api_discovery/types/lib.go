// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_storage_api_discovery

type Result struct{}

type Config struct {
	Name      string `yaml:"name" default:"storage-api-discovery-service"`
	Namespace string `yaml:"namespace" default:"storage-api"`
	Skip      bool   `yaml:"skip" default:"false"`
}
