// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagecache/types"
)

// AuthenticateImageRegistry logs in on this client's selected builder without
// routing local credentials through the general command/script logger.
func (c Client) AuthenticateImageRegistry(config cachetypes.Config) error {
	if !c.remote {
		return imagecache.AuthenticateLocal(config)
	}
	return imagecache.AuthenticateRemote(config, c.RunScript)
}
