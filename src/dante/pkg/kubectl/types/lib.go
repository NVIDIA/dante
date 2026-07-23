// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kubectl

type Config struct {
	KubeConfigPath string `yaml:"kubeconfig_path" envconfig:"config_path" envalias:"KUBECONFIG" path:"true"`
}
