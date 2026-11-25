// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package log

import (
	"testing"

	"github.com/nvidia/dante/src/dante/tasks"
)

func TestDoubleSuggestionLockNoHang(t *testing.T) {
	w := &tasks.WorkflowConfig{}
	Suggestion("foo", w, &w.Global, "bar")
	Suggestion("foo", w, &w.Global, "bar")
	_ = LoadSuggestions()
	Suggestion("foo", w, &w.Global, "bar")
}
