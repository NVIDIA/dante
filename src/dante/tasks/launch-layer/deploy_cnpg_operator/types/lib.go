// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_cnpg_operator

// Config controls the CloudNativePG operator Helm release.
type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip deploy-cnpg-operator"`
}

// Result records that the CloudNativePG operator was deployed.
type Result struct {
	Done bool `yaml:"done"`
}
