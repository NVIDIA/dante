// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package integrate_nico_stratum_sim

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestDatasetUITopologyWait(t *testing.T) {
	t.Run("permanent error fails immediately", func(t *testing.T) {
		calls := 0
		failure := errors.New("invalid rack schema")
		err := waitDatasetUITopology(context.Background(), time.Second, time.Millisecond, func(context.Context) error { calls++; return failure })
		assert.Assert(t, errors.Is(err, failure))
		assert.Equal(t, calls, 1)
	})
	t.Run("transient read recovers", func(t *testing.T) {
		calls := 0
		err := waitDatasetUITopology(context.Background(), time.Second, time.Millisecond, func(context.Context) error {
			calls++
			if calls == 1 {
				return &nico.MachineFlowAPIError{Retryable: true}
			}
			return nil
		})
		assert.NilError(t, err)
		assert.Equal(t, calls, 2)
	})
	t.Run("bounded independently of parent", func(t *testing.T) {
		err := waitDatasetUITopology(context.Background(), 20*time.Millisecond, time.Millisecond, func(context.Context) error { return &nico.MachineFlowAPIError{Retryable: true} })
		assert.Assert(t, errors.Is(err, context.DeadlineExceeded))
	})
}
