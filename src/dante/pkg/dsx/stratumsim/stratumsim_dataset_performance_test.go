// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestDatasetPerformanceIsScopedAndValidated(t *testing.T) {
	parent := context.Background()
	stress, err := WithDatasetPerformance(parent, "stress")
	if err != nil || datasetWorkers(stress, 20, 100) != 100 || datasetWorkers(parent, 20, 100) != 20 {
		t.Fatalf("stress must not change its parent: %v", err)
	}
	for _, name := range []string{"", "standard"} {
		standard, err := WithDatasetPerformance(stress, name)
		if err != nil || datasetWorkers(standard, 20, 100) != 20 {
			t.Fatalf("standard must override an inherited stress profile: %v", err)
		}
	}
	if _, err := WithDatasetPerformance(parent, "unlimited"); err == nil {
		t.Fatal("unknown profile accepted")
	}
}

func TestDatasetStressWorkerBounds(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int
		run   func(context.Context, int, func(context.Context, int) error) error
	}{
		{"inventory", 64, forEachStratumSIMDatasetItem},
		{"instances", 8, forEachStratumSIMDatasetInstance},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			ctx, _ = WithDatasetPerformance(ctx, "stress")
			var started, completed atomic.Int32
			release := make(chan struct{})
			err := tc.run(ctx, tc.limit*2, func(ctx context.Context, _ int) error {
				if started.Add(1) == int32(tc.limit) {
					close(release)
				}
				select {
				case <-release:
					completed.Add(1)
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			if err != nil || completed.Load() != int32(tc.limit*2) {
				t.Fatalf("stress pool did not process the full scope: completed=%d err=%v", completed.Load(), err)
			}
		})
	}
}
