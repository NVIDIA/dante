// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

type Config struct {
	Mode string `yaml:"mode" envconfig:"mode" default:"ngc" helptext:"Set to ngc or direct - NGC makes calls to NVCF via NGC, Direct makes calls directly to the NVCF API. These have different routes and auth flows."`

	AdminToken   string       `yaml:"admin_token" envconfig:"admin_token" envalias:"NVCF_ADMIN_TOKEN" helptext:"The admin token for a specific NVCF Self Hosted Control plane. Useful if you're testing a pre-deploy, self-hosted NVCF control plane." secret:"true"`
	NCAId        string       `yaml:"nca_id" envconfig:"nca_id" envalias:"NVCF_NCA_ID" default:"nvcf-default" helptext:"The NCAID to use when making NVCF API calls"`
	GRPCEndpoint GRPCEndpoint `yaml:"grpc_endpoint" envconfig:"grpc_endpoint" helptext:"Information about the gRPC Endpoint to connect to."`
	APIEndpoint  APIEndpoint  `yaml:"api_endpoint" envconfig:"api_endpoint" helptext:"Information about the API Endpoint to connect to."`
}

type GRPCEndpoint struct {
	Scheme string `yaml:"scheme" default:"https://" helptext:"The scheme to use for gRPC traffic"`
	Host   string `yaml:"host" default:"grpc.nvcf.nvidia.com" helptext:"The host for the gRPC endpoint"`
	Port   uint16 `yaml:"port" default:"443" helptext:"The port for the gRPC endpoint"`
}

type APIEndpoint struct {
	Scheme string `yaml:"scheme" default:"https://" helptext:"The scheme to use for API traffic"`
	Host   string `yaml:"host" envconfig:"host" default:"api.ngc.nvidia.com" helptext:"The host for the API endpoint"`
	Port   uint16 `yaml:"port" envconfig:"port" default:"443" helptext:"The port for the API endpoint"`
}
