// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package exec

import (
	"fmt"

	"github.com/nvidia/dante/src/dante/pkg/log"
)

func (c *Cmd) dryRun() error {
	log.Debug(fmt.Sprintf("DRY RUN: %s %+v", c.Path, c.Args), "env", c.Env, "dir", c.Dir)
	if err := writeRecordEvent("exec", c.Path, c.Args); err != nil {
		return err
	}
	return nil
}
