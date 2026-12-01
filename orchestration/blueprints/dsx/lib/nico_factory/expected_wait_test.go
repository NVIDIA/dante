// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLessonInventoryWaitAndConflict(t *testing.T) {
	r, s, records := prepared(t)
	c := Client{RPC: fakeRPC(nil)}
	if _, err := c.initialPlan(context.Background(), r, s); !errors.Is(err, errExpectedInventoryPending) {
		t.Fatalf("missing declarations: %v", err)
	}
	enabled := true
	r.WaitExpectedInventory = &enabled
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	if _, err := c.initialPlan(ctx, r, s); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait deadline: %v", err)
	}
	// A declaration arriving through the lesson API unblocks the same plan.
	c.RPC = fakeRPC(records)
	if _, err := c.initialPlan(context.Background(), r, s); err != nil {
		t.Fatal(err)
	}
	for i := range records {
		if records[i].Desired["chassisSerialNumber"] != nil {
			records[i].Desired["chassisSerialNumber"] = "conflicting-serial"
		}
	}
	c.RPC = fakeRPC(records)
	_, err := c.initialPlan(context.Background(), r, s)
	if err == nil || errors.Is(err, errExpectedInventoryPending) {
		t.Fatalf("conflict must fail immediately: %v", err)
	}
}
