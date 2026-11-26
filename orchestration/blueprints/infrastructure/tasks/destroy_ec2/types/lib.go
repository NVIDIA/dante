// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_ec2

type Config struct {
	Name         string   `yaml:"name"`
	PublicKey    string   `yaml:"public_key"`
	AllowedCIDRs []string `yaml:"allowed_cidrs"`
	Skip         bool     `yaml:"skip" default:"false"`
}

// Result contains any outputs from the destroy_ec2 task
// that might be needed by subsequent states
type Result struct {
	// Add any fields that need to be passed to other states
}
