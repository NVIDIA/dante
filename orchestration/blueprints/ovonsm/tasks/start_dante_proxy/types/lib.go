// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package start_dante_proxy

type BrokerConfig struct {
	CookieName              string            `yaml:"cookie_name" default:"dante-broker" helptext:"Cookie name used to read the broker user id"`
	UserSignalingAddressMap map[string]string `yaml:"user_signaling_address_map" default:"" helptext:"Mapping from broker user id to signaling address (host:port or URL). Supports ws://, wss://, http://, and https:// prefixes. Defaults to ws/http when scheme is omitted."`
}

type NVCFConfig struct {
	FunctionID string `yaml:"function_id" helptext:"Function ID used in nvcf mode. If unset, uses create-nvcf-function result"`
	VersionID  string `yaml:"version_id" helptext:"Function version ID used in nvcf mode. If unset, uses create-nvcf-function result"`
	APIKey     string `yaml:"api_key" secret:"true" helptext:"API key used in nvcf mode. If unset, uses NGC API key or get-nvcf-api-key output"`
}

// Config contains configuration for starting Dante's signaling proxy.
type Config struct {
	Host                  string `yaml:"host" default:"0.0.0.0" helptext:"Host interface used by the proxy listener"`
	Port                  int    `yaml:"port" default:"8844" helptext:"Port used by the proxy listener"`
	Mode                  string `yaml:"mode" default:"nvcf" helptext:"Proxy mode. Valid values are 'nvcf' and 'broker'"`
	EnableSelfSignedCerts *bool  `yaml:"enable_self_signed_certs" default:"false" helptext:"If true, generate a self-signed TLS certificate and serve the proxy over HTTPS"`
	Skip                  bool   `yaml:"skip" default:"false" helptext:"Skip this task entirely"`

	NVCF   NVCFConfig   `yaml:"nvcf" helptext:"NVCF mode configuration"`
	Broker BrokerConfig `yaml:"broker" helptext:"Broker mode configuration for user-to-signaling routing"`
}

// Result contains any outputs from the start_dante_proxy task
// that might be needed by subsequent tasks
type Result struct {
	ProxyAddress string
	ProxyPort    int
	Mode         string

	// To avoid circular dependencies, we return the proxy as an any.
	// It will return nil if the proxy is not created/launched.
	Proxy any `json:"-"`
}
