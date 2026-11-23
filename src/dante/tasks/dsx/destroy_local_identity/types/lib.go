// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_local_identity

import (
	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
)

// Config removes what deploy-local-identity started on the workflow's SSH target.
type Config struct {
	Skip    *bool  `yaml:"skip" default:"false" helptext:"Skip the local identity teardown"`
	DataDir string `yaml:"data_dir" default:"/var/lib/dante/local-identity" helptext:"The data_dir deploy-local-identity used; deleted only with purge"`
	Purge   *bool  `yaml:"purge" default:"false" helptext:"Also delete data_dir (lab CA, OpenBao data and init record, realm file); by default a later deploy reuses them"`
}

type Result = local_identity.DestroyResult
