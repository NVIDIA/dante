// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ngc

type Config struct {
	APIKey string `yaml:"api_key" envconfig:"api_key" envalias:"NGC_CLI_API_KEY,NGC_PERSONAL_API_KEY" helptext:"Go to https://org.ngc.nvidia.com/setup to generate an NGC API Key to set here." secret:"true"`
	Org    string `yaml:"org"`
	Team   string `yaml:"team"`
}
