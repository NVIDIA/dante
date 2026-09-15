// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package cli

import (
	"context"

	"github.com/nvidia/dante/src/vm/internal/app"
	"github.com/nvidia/dante/src/vm/internal/diagnostic"
)

func (c *CLI) detachConfigDrive(ctx context.Context, args []string) int {
	if len(args) != 1 {
		return c.usageFail(requiredInput("machine", "vm machine detach-config-drive", "vm machine detach-config-drive <machine>"))
	}
	service := c.machineApplicationService()
	if service.DetachConfigDrive == nil {
		return c.fail(&diagnostic.Error{Code: diagnostic.CodeUnavailable, Summary: "detach configuration drive capability is unavailable"})
	}
	response, err := service.DetachConfigDrive(ctx, app.MachineTargetRequest{Target: args[0]})
	if err != nil {
		return c.fail(err)
	}
	c.printStdout(response.Machine.ID)
	return 0
}
