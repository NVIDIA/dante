// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"os"
	"testing"

	"github.com/kelseyhightower/envconfig"
	"gotest.tools/v3/assert"
)

func TestEndpointDefaults(t *testing.T) {
	// Clear any environment variables that might interfere
	os.Unsetenv("DANTE_GRPC_ENDPOINT_HOST")
	os.Unsetenv("DANTE_GRPC_ENDPOINT_PORT")
	os.Unsetenv("DANTE_API_ENDPOINT_HOST")
	os.Unsetenv("DANTE_API_ENDPOINT_PORT")

	// Create a Config with zero values
	var config Config

	// Apply defaults using envconfig
	err := envconfig.Process("dante", &config)
	assert.NilError(t, err)

	// Verify gRPC endpoint defaults
	t.Logf("GRPCEndpoint.Host = %q", config.GRPCEndpoint.Host)
	assert.Equal(t, config.GRPCEndpoint.Host, "grpc.nvcf.nvidia.com", "GRPCEndpoint.Host should default to grpc.nvcf.nvidia.com")

	t.Logf("GRPCEndpoint.Port = %d", config.GRPCEndpoint.Port)
	assert.Equal(t, config.GRPCEndpoint.Port, uint16(443), "GRPCEndpoint.Port should default to 443")

	// Verify API endpoint defaults
	t.Logf("APIEndpoint.Host = %q", config.APIEndpoint.Host)
	assert.Equal(t, config.APIEndpoint.Host, "api.ngc.nvidia.com", "APIEndpoint.Host should default to api.ngc.nvidia.com")

	t.Logf("APIEndpoint.Port = %d", config.APIEndpoint.Port)
	assert.Equal(t, config.APIEndpoint.Port, uint16(443), "APIEndpoint.Port should default to 443")
}

func TestEndpointDefaults_OverrideWithEnvVars(t *testing.T) {
	// Set environment variables to override defaults
	os.Setenv("DANTE_GRPC_ENDPOINT_HOST", "custom-grpc.example.com")
	os.Setenv("DANTE_GRPC_ENDPOINT_PORT", "8080")
	os.Setenv("DANTE_API_ENDPOINT_HOST", "custom-api.example.com")
	os.Setenv("DANTE_API_ENDPOINT_PORT", "9090")
	defer func() {
		os.Unsetenv("DANTE_GRPC_ENDPOINT_HOST")
		os.Unsetenv("DANTE_GRPC_ENDPOINT_PORT")
		os.Unsetenv("DANTE_API_ENDPOINT_HOST")
		os.Unsetenv("DANTE_API_ENDPOINT_PORT")
	}()

	// Create a Config with zero values
	var config Config

	// Apply envconfig (which will use env vars over defaults)
	err := envconfig.Process("dante", &config)
	assert.NilError(t, err)

	// Verify custom values from environment variables
	t.Logf("GRPCEndpoint.Host = %q (expected: custom-grpc.example.com)", config.GRPCEndpoint.Host)
	assert.Equal(t, config.GRPCEndpoint.Host, "custom-grpc.example.com", "GRPCEndpoint.Host should use env var value")

	t.Logf("GRPCEndpoint.Port = %d (expected: 8080)", config.GRPCEndpoint.Port)
	assert.Equal(t, config.GRPCEndpoint.Port, uint16(8080), "GRPCEndpoint.Port should use env var value")

	t.Logf("APIEndpoint.Host = %q (expected: custom-api.example.com)", config.APIEndpoint.Host)
	assert.Equal(t, config.APIEndpoint.Host, "custom-api.example.com", "APIEndpoint.Host should use env var value")

	t.Logf("APIEndpoint.Port = %d (expected: 9090)", config.APIEndpoint.Port)
	assert.Equal(t, config.APIEndpoint.Port, uint16(9090), "APIEndpoint.Port should use env var value")
}
