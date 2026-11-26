// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package tasks

import ()

type VisualizerOpenClawProxyConfig struct {
	Enabled   *bool  `yaml:"enabled" default:"true" helptext:"If true, serve the OpenClaw dashboard through the Visualizer reverse proxy"`
	Path      string `yaml:"path" default:"/proxy/openclaw/" helptext:"Browser-facing Visualizer path used for the OpenClaw dashboard proxy"`
	LocalHost string `yaml:"local_host" default:"127.0.0.1" helptext:"Local host where the DANTE-owned OpenClaw SSH forward listens"`
	LocalPort int    `yaml:"local_port" default:"18789" helptext:"Local port where the DANTE-owned OpenClaw SSH forward listens"`
}

type VisualizerHermesProxyConfig struct {
	Enabled   *bool  `yaml:"enabled" default:"true" helptext:"If true, serve the NemoHermes dashboard through the Visualizer reverse proxy"`
	Path      string `yaml:"path" default:"/proxy/nemohermes/" helptext:"Browser-facing Visualizer path used for the NemoHermes dashboard proxy"`
	LocalHost string `yaml:"local_host" default:"127.0.0.1" helptext:"Local host where the DANTE-owned NemoHermes SSH forward listens"`
	LocalPort int    `yaml:"local_port" default:"19119" helptext:"Local port where the DANTE-owned NemoHermes SSH forward listens"`
}
