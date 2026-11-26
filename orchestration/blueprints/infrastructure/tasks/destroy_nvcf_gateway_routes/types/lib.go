// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nvcf_gateway_routes

type Result struct{}

type Config struct {
	EnvoyGatewayName string `yaml:"envoy_gateway_name" default:"eg" helptext:"Name of the Envoy Gateway Helm release to uninstall"`
}
