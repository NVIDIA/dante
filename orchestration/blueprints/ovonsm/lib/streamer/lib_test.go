// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package streamer

import (
	"net/url"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestGetLink(t *testing.T) {
	tests := []struct {
		name     string
		config   tasks.WorkflowConfig
		expected string
	}{
		{
			name: "basic configuration",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Streamer: tasks.StreamerConfig{
						Host: "127.0.0.1",
						Port: 8080,
					},
				},
			},
			expected: "http://127.0.0.1:8080?forceWSS=false&maxReconnects=0&showControls=false&signalingserver=127.0.0.1&useNVCF=true",
		},
		{
			name: "with show controls enabled",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Streamer: tasks.StreamerConfig{
						Host:         "localhost",
						Port:         9000,
						ShowControls: true,
					},
				},
			},
			expected: "http://localhost:9000?forceWSS=false&maxReconnects=0&showControls=true&signalingserver=127.0.0.1&useNVCF=true",
		},
		{
			name: "with media server override",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Streamer: tasks.StreamerConfig{
						Host:                "192.168.1.100",
						Port:                8080,
						MediaServerOverride: "192.168.1.200",
					},
				},
			},
			expected: "http://192.168.1.100:8080?forceWSS=false&maxReconnects=0&mediaserver=192.168.1.200&showControls=false&signalingserver=127.0.0.1&useNVCF=true",
		},
		{
			name: "with media port override",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Streamer: tasks.StreamerConfig{
						Host:              "10.0.0.1",
						Port:              8080,
						MediaPortOverride: 9090,
					},
				},
			},
			expected: "http://10.0.0.1:8080?forceWSS=false&maxReconnects=0&mediaport=9090&showControls=false&signalingserver=127.0.0.1&useNVCF=true",
		},
		{
			name: "with both media overrides",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Streamer: tasks.StreamerConfig{
						Host:                "172.16.0.1",
						Port:                8080,
						MediaServerOverride: "172.16.0.100",
						MediaPortOverride:   9090,
					},
				},
			},
			expected: "http://172.16.0.1:8080?forceWSS=false&maxReconnects=0&mediaport=9090&mediaserver=172.16.0.100&showControls=false&signalingserver=127.0.0.1&useNVCF=true",
		},
		{
			name: "NVCF environment with default proxy",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Environment: tasks.EnvironmentNVCF,
					Streamer: tasks.StreamerConfig{
						Host: "127.0.0.1",
						Port: 8080,
					},
					Proxy: tasks.ProxyConfig{
						Host: "0.0.0.0",
						Port: 8844,
					},
				},
			},
			expected: "http://127.0.0.1:8080?forceWSS=false&maxReconnects=0&showControls=false&signalingserver=127.0.0.1&signalingport=8844&useNVCF=true",
		},
		{
			name: "generic k8s uses direct streaming",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Environment: tasks.EnvironmentGenericK8s,
					Streamer: tasks.StreamerConfig{
						Host: "127.0.0.1",
						Port: 8080,
					},
				},
			},
			expected: "http://127.0.0.1:8080?forceWSS=false&maxReconnects=0&showControls=false&signalingserver=127.0.0.1&useNVCF=false",
		},
		{
			name: "NVCF environment with custom proxy host",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Environment: tasks.EnvironmentNVCF,
					Streamer: tasks.StreamerConfig{
						Host: "192.168.1.100",
						Port: 8080,
					},
					Proxy: tasks.ProxyConfig{
						Host: "192.168.1.200",
						Port: 8844,
					},
				},
			},
			expected: "http://192.168.1.100:8080?forceWSS=false&maxReconnects=0&showControls=false&signalingserver=192.168.1.200&signalingport=8844&useNVCF=true",
		},
		{
			name: "complex configuration with all options",
			config: tasks.WorkflowConfig{
				Global: tasks.GlobalConfig{
					Environment: tasks.EnvironmentNVCF,
					Streamer: tasks.StreamerConfig{
						Host:                "example.com",
						Port:                443,
						ShowControls:        true,
						MediaServerOverride: "media.example.com",
						MediaPortOverride:   8080,
					},
					Proxy: tasks.ProxyConfig{
						Host: "proxy.example.com",
						Port: 8844,
					},
				},
			},
			expected: "http://example.com:443?forceWSS=false&maxReconnects=0&mediaserver=media.example.com&mediaport=8080&showControls=true&signalingserver=proxy.example.com&signalingport=8844&useNVCF=true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := GetLink(tt.config, GetLinkRequest{})
			exp, err := url.Parse(tt.expected)
			assert.NilError(t, err)

			res, err := url.Parse(result)
			assert.NilError(t, err)

			expQPS, err := url.ParseQuery(exp.RawQuery)
			assert.NilError(t, err)
			exp.RawQuery = ""

			resQPS, err := url.ParseQuery(res.RawQuery)
			assert.NilError(t, err)
			res.RawQuery = ""

			assert.DeepEqual(t, res, exp)
			assert.DeepEqual(t, resQPS, expQPS)
		})
	}
}
