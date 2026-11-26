// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package connect_nemoclaw_vm

type Result struct {
	Hostname string          `yaml:"hostname"`
	User     string          `yaml:"user"`
	Forwards []ForwardResult `yaml:"forwards"`
}

type ForwardResult struct {
	Name       string `yaml:"name"`
	LocalHost  string `yaml:"local_host"`
	LocalPort  int    `yaml:"local_port"`
	RemoteHost string `yaml:"remote_host"`
	RemotePort int    `yaml:"remote_port"`
}

type Config struct {
	Skip *bool `yaml:"skip" default:"false" helptext:"If true, skip this task"`

	Hostname string `yaml:"hostname" helptext:"Hostname or IP address of the NemoClaw host to connect to"`
	User     string `yaml:"user" helptext:"SSH username used to connect to the NemoClaw host"`

	ConnectTimeoutSeconds int `yaml:"connect_timeout_seconds" default:"300" helptext:"Maximum seconds to keep retrying SSH connection setup before failing the task"`
	RetryIntervalSeconds  int `yaml:"retry_interval_seconds" default:"5" helptext:"Seconds between SSH connection setup retries"`

	Forwards []ForwardConfig `yaml:"forwards" helptext:"Local SSH forwards to keep alive for the duration of the Dante process"`
}

type ForwardConfig struct {
	Name   string `yaml:"name" helptext:"Human-readable name for this port forward"`
	Local  string `yaml:"local,omitempty" helptext:"Compact local listener endpoint in host:port form, for example 127.0.0.1:18789"`
	Remote string `yaml:"remote,omitempty" helptext:"Compact remote target endpoint in host:port form as seen from the NemoClaw host, for example 127.0.0.1:18789"`

	LocalHost  string `yaml:"local_host,omitempty" default:"127.0.0.1" helptext:"Legacy local host address where Dante listens for this forward. Prefer local"`
	LocalPort  int    `yaml:"local_port,omitempty" helptext:"Legacy local port where Dante listens for this forward. Prefer local"`
	RemoteHost string `yaml:"remote_host,omitempty" default:"127.0.0.1" helptext:"Legacy remote host address reachable from the NemoClaw host. Prefer remote"`
	RemotePort int    `yaml:"remote_port,omitempty" helptext:"Legacy remote port reachable from the NemoClaw host. Prefer remote"`
}
