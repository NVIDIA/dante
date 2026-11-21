// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"errors"
	"testing"
	"time"
)

func TestTogetherRunsStagesAtTheSameTimeAndReturnsEveryError(t *testing.T) {
	coreFailed, restFailed := errors.New("core failed"), errors.New("rest failed")
	// Each stage finishes only after the other has started, so running them
	// one after the other would never return.
	coreStarted, restStarted := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- together(
			func() error { close(coreStarted); <-restStarted; return coreFailed },
			func() error { close(restStarted); <-coreStarted; return restFailed },
		)
	}()
	select {
	case err := <-done:
		if !errors.Is(err, coreFailed) || !errors.Is(err, restFailed) {
			t.Fatalf("together() = %v, want both stage errors", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stages did not run at the same time")
	}
	if err := together(func() error { return nil }, func() error { return nil }); err != nil {
		t.Fatalf("together() = %v, want nil", err)
	}
}
