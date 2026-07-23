// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kitwebexerciser

import (
	"sync"

	"github.com/nvidia/dante/src/dante/pkg/kitwebexerciser/types"
)

// Re-export types for convenience so callers can use kitwebexerciser.TestSpec etc.

type TestSpec = types.TestSpec
type TestCase = types.TestCase
type TestStep = types.TestStep
type ValidationRule = types.ValidationRule
type TestReport = types.TestReport
type StepResult = types.StepResult
type Timing = types.Timing

// stepContext holds runtime state during test execution.
type stepContext struct {
	stepResults map[string]interface{} // Results keyed by step ID
	testFileDir string                 // Directory of test file for path resolution

	// Event waiting infrastructure
	waiters      map[int]*eventWaiter // Active event waiters indexed by ID
	waitersMutex sync.RWMutex         // Protects waiters map
	nextWaiterID int                  // Counter for generating waiter IDs
}

// eventWaiter represents a step waiting for a specific event
type eventWaiter struct {
	rules   []ValidationRule
	channel chan map[string]interface{}
}
