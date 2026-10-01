// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico_lab

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

func (c Client) authenticateImageRegistry(config cachetypes.Config) error {
	if c.local {
		return imagecache.AuthenticateLocal(config)
	}
	return imagecache.AuthenticateRemote(config, func(script string, env map[string]string) error {
		_, err := c.runWithEnv(script, env)
		return err
	})
}
