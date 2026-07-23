// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package ngc provides a client for interacting with NVIDIA GPU Cloud (NGC).
// It manages NGC API credentials and configuration.
package ngc

import (
	"os"

	types "github.com/nvidia/dante/src/dante/pkg/ngc/types"
)

type Client struct {
	conf types.Config
}

func NewClient(conf types.Config) Client {
	// TODO acwrenn
	// What other NGC methods do we need?
	if conf.APIKey != "" {
		os.Setenv("NGC_CLI_API_KEY", conf.APIKey)
	}
	return Client{
		conf: conf,
	}
}
