// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"github.com/nvidia/dante/src/dante/pkg/aws"
	"github.com/nvidia/dante/src/dante/pkg/azure"
	"github.com/nvidia/dante/src/dante/pkg/ngc"
	"github.com/nvidia/dante/src/dante/pkg/tofu"
	"github.com/nvidia/dante/src/dante/tasks"
)

func validateClients(c tasks.WorkflowConfig) error {
	var err error

	_ = aws.NewClient(c.AWS)
	_ = azure.NewClient(c.AKS)
	_ = ngc.NewClient(c.NGC)
	_, err = tofu.NewClient(c.Tofu)
	if err != nil {
		return err
	}
	return nil
}
