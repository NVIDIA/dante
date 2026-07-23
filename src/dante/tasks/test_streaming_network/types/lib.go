// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package test_streaming_network

import (
	"time"
)

type Config struct {
	SignalingServers  []ServerConfig `yaml:"signaling_servers,omitempty" helptext:"Server configurations for testing signaling servers"`
	MediaServers      []ServerConfig `yaml:"media_servers,omitempty" helptext:"Server configurations for testing media servers"`
	ConcurrentClients int            `yaml:"concurrent_clients" default:"1" helptext:"Number of concurrent clients to simulate"`
	TestDuration      time.Duration  `yaml:"test_duration" default:"10s" helptext:"Duration of the test"`
	Skip              bool           `yaml:"skip" default:"false" helptext:"If true, skip this task"`
}

type ServerConfig struct {
	Address string `yaml:"address" helptext:"IP or DNS name"`
	Port    int    `yaml:"port" helptext:"Port number"`
	Secure  bool   `yaml:"secure,omitempty" helptext:"Whether to use secure WebSocket (wss://)"`
}

type Result struct {
	SignalingTests []SignalingTest `json:"signaling_tests"`
}

type SignalingTest struct {
	Host       string      `json:"host" helptext:"Original hostname"`
	ResolvedIP string      `json:"resolved_ip" helptext:"Specific IP being tested"`
	Port       int         `json:"port" helptext:"Port number"`
	Success    bool        `json:"success" helptext:"Whether the test succeeded"`
	Error      string      `json:"error,omitempty" helptext:"Error message if test failed"`
	MediaTests []MediaTest `json:"media_tests,omitempty" helptext:"Media tests conducted through this connection"`
}

type MediaTest struct {
	Host       string `json:"host" helptext:"Original hostname"`
	ResolvedIP string `json:"resolved_ip" helptext:"Specific IP being tested"`
	Port       int    `json:"port" helptext:"Port number"`
	Success    bool   `json:"success" helptext:"Whether the test succeeded"`
	Error      string `json:"error,omitempty" helptext:"Error message if test failed"`
}
