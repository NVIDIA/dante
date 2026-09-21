// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
)

type datasetPerformanceKey struct{}

// WithDatasetPerformance selects request-scoped dataset limits, never process
// globals. The stress profile is an explicit lab experiment, not a safe maximum.
func WithDatasetPerformance(ctx context.Context, profile string) (context.Context, error) {
	switch profile {
	case "", "standard":
		return context.WithValue(ctx, datasetPerformanceKey{}, "standard"), nil
	case "stress":
		return context.WithValue(ctx, datasetPerformanceKey{}, profile), nil
	default:
		return nil, fmt.Errorf("unknown dataset_performance_profile %q: use standard or stress", profile)
	}
}

func datasetWorkers(ctx context.Context, standard, stress int) int {
	if ctx.Value(datasetPerformanceKey{}) == "stress" {
		return stress
	}
	return standard
}
