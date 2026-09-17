// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package enable_vmaas_dh_services

// Config controls enable-vmaas-dh-services.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip enable-vmaas-dh-services"`
}

// Result records what enable-vmaas-dh-services produced.
type Result struct {
	Done bool `yaml:"done"`
}
