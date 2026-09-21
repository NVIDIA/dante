// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDatasetReExploreDefersOnlyUndiscoveredEndpoints(t *testing.T) {
	for _, tc := range []struct {
		method    string
		code      codes.Code
		wantError bool
	}{
		{"ReExploreEndpoint", codes.NotFound, false},
		{"ClearSiteExplorationError", codes.NotFound, true},
		{"ReExploreEndpoint", codes.PermissionDenied, true},
		{"ReExploreEndpoint", codes.Unavailable, true},
		{"ReExploreEndpoint", codes.DeadlineExceeded, true},
	} {
		t.Run(tc.method+tc.code.String(), func(t *testing.T) {
			calls := 0
			err := reExploreStratumSIMDatasetEndpoints(context.Background(), []string{"198.19.0.1"}, func(_ context.Context, method, _ string) error {
				calls++
				if method == tc.method {
					return fmt.Errorf("wrapped RPC: %w", status.Error(tc.code, "test"))
				}
				return nil
			})
			if (err != nil) != tc.wantError {
				t.Fatalf("error=%v wantError=%v", err, tc.wantError)
			}
			wantCalls := 2
			if tc.method == "ClearSiteExplorationError" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Fatalf("calls=%d want=%d", calls, wantCalls)
			}
		})
	}
}

func TestDatasetIOBoundsConcurrencyAndPreservesResultSlots(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active, peak, started atomic.Int32
	release := make(chan struct{})
	results := make([]int, 64)
	err := forEachStratumSIMDatasetItem(ctx, len(results), func(ctx context.Context, i int) error {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		if started.Add(1) == 20 {
			close(release)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return ctx.Err()
		}
		results[i] = i + 1
		return nil
	})
	if err != nil || peak.Load() != 20 || active.Load() != 0 {
		t.Fatalf("peak=%d active=%d error=%v", peak.Load(), active.Load(), err)
	}
	for i, got := range results {
		if got != i+1 {
			t.Fatalf("result %d moved or omitted: %d", i, got)
		}
	}
}

func TestDatasetReExplorePreservesPerEndpointOrder(t *testing.T) {
	var mu sync.Mutex
	calls := map[string][]string{}
	addresses := make([]string, 64)
	for i := range addresses {
		addresses[i] = fmt.Sprintf("198.19.0.%d", i+1)
	}
	err := reExploreStratumSIMDatasetEndpoints(context.Background(), addresses, func(ctx context.Context, method, address string) error {
		mu.Lock()
		defer mu.Unlock()
		calls[address] = append(calls[address], method)
		return nil
	})
	if err != nil || len(calls) != len(addresses) {
		t.Fatalf("calls=%d error=%v", len(calls), err)
	}
	for _, address := range addresses {
		if !reflect.DeepEqual(calls[address], []string{"ClearSiteExplorationError", "ReExploreEndpoint"}) {
			t.Fatalf("incorrect endpoint sequence for %s: %v", address, calls[address])
		}
	}
}

func TestDatasetReExploreFailureCancelsAndJoinsWithoutReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	failure := errors.New("uncertain endpoint mutation")
	var active, started atomic.Int32
	release := make(chan struct{})
	addresses := make([]string, 100)
	for i := range addresses {
		addresses[i] = fmt.Sprint(i)
	}
	err := reExploreStratumSIMDatasetEndpoints(ctx, addresses, func(ctx context.Context, method, address string) error {
		if method != "ClearSiteExplorationError" {
			return errors.New("re-exploration must not follow a failed clear")
		}
		active.Add(1)
		defer active.Add(-1)
		if started.Add(1) == 20 {
			close(release)
		}
		if address == "0" {
			select {
			case <-release:
				return failure
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		<-ctx.Done()
		return ctx.Err()
	})
	if !errors.Is(err, failure) || active.Load() != 0 || started.Load() != 20 {
		t.Fatalf("active=%d started=%d error=%v", active.Load(), started.Load(), err)
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	err = forEachStratumSIMDatasetItem(cancelled, 100, func(context.Context, int) error {
		t.Fatal("scheduled work after cancellation")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
