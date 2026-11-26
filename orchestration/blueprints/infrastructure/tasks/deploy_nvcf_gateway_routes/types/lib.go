// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nvcf_gateway_routes

import "time"

// Result contains the output from deploying NVCF Gateway Routes
type Result struct {
	GatewayAddress string `helptext:"The NLB address assigned to the NVCF Gateway"`
}

// Config defines configuration for deploying NVCF Gateway Routes
// for Omniverse on self-managed Kubernetes clusters.
type Config struct {
	Skip                bool          `yaml:"skip" default:"false" helptext:"If true, skip this task"`
	GatewayAPIVersion   string        `yaml:"gateway_api_version" default:"v1.1.0" helptext:"Version of Gateway API CRDs to install"`
	EnvoyGatewayVersion string        `yaml:"envoy_gateway_version" default:"v1.1.2" helptext:"Version of Envoy Gateway to install"`
	EnvoyGatewayChart   string        `yaml:"envoy_gateway_chart" default:"oci://docker.io/envoyproxy/gateway-helm" helptext:"OCI registry path for Envoy Gateway Helm chart"`
	EnvoyGatewayName    string        `yaml:"envoy_gateway_name" default:"eg" helptext:"Name for the Envoy Gateway Helm release and GatewayClass"`
	GatewayListenerHTTP int           `yaml:"gateway_listener_http_port" default:"80" helptext:"HTTP listener port for the Gateway"`
	GatewayListenerTCP  int           `yaml:"gateway_listener_tcp_port" default:"10081" helptext:"TCP listener port for the Gateway"`
	ChartPath           string        `yaml:"chart_path" default:"nvcf-gateway-routes/chart" path:"true" helptext:"Path to the NVCF Gateway Routes Helm chart"`
	Domain              string        `yaml:"domain" helptext:"Domain to use for routes. If empty, will auto-detect from Gateway NLB address"`
	AllowedCIDRs        []string      `yaml:"allowed_cidrs" default:"" helptext:"Optional CIDR blocks allowed to reach the Gateway Service (loadBalancerSourceRanges)"`
	DNSVerifyTimeout    time.Duration `yaml:"dns_verify_timeout" default:"5m" helptext:"Timeout for DNS resolution verification. Set to 0 to skip DNS verification"`
	// TODO: Add AWS config block with Route53 Hosted Zone ID and external-dns configuration for automatic DNS management
	// TODO: Add TLS config block with certificate ARN/secret configuration and HTTPS listener support
}
