// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ip

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	// StartNamespace execs its own binary. This package-local child exercises
	// the real unshare-to-exec transition without creating or booting a VM.
	if os.Getenv("VM_TEST_LIVE_NAMESPACE") == "1" && len(os.Args) == 3 && os.Args[1] == "_network-anchor" && strings.HasPrefix(os.Args[2], "ip-startup-test-") {
		for {
			time.Sleep(time.Hour)
		}
	}
	os.Exit(m.Run())
}

func TestLiveNamespaceStartupReturnsOwnedAnchor(t *testing.T) {
	if os.Getenv("VM_TEST_LIVE_NAMESPACE") != "1" {
		t.Skip("set VM_TEST_LIVE_NAMESPACE=1 on an authorized namespace test host")
	}
	client := NewLive()
	for attempt := range 12 {
		owner := fmt.Sprintf("ip-startup-test-%d-%d", os.Getpid(), attempt)
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		pid, err := client.StartNamespace(ctx, owner)
		cancel()
		if err != nil {
			t.Fatalf("start %d: %v", attempt, err)
		}
		observed, observeErr := client.ObserveNamespace(pid, owner)
		stopErr := client.StopNamespace(t.Context(), pid)
		if observeErr != nil || stopErr != nil {
			t.Fatalf("attempt %d: observe: %v; stop: %v", attempt, observeErr, stopErr)
		}
		if !observed.Alive || !observed.Owned || observed.ProcessStartTime == 0 || observed.HostBootID == "" {
			t.Fatalf("attempt %d returned an unready namespace: %#v", attempt, observed)
		}
	}
}
