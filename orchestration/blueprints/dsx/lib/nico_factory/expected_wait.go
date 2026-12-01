// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"errors"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"time"
)

// initialPlan permits the workshop's declarations to arrive through the lesson
// APIs. It performs reads only; full ownership and identity preflight still
// precedes every installation or enrollment write.
func (c Client) initialPlan(ctx context.Context, r Request, s stratumsim.Result) (plan, error) {
	for {
		p, err := c.makePlan(ctx, r, s)
		if err == nil || r.WaitExpectedInventory == nil || !*r.WaitExpectedInventory || !errors.Is(err, errExpectedInventoryPending) {
			return p, err
		}
		log.Notice(err.Error())
		select {
		case <-ctx.Done():
			return p, fmt.Errorf("waiting for lesson inventory: %w", ctx.Err())
		case <-time.After(10 * time.Second):
		}
	}
}
