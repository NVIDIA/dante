// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func datasetPoolRequests(n int) []StratumSIMHostRequest {
	requests := make([]StratumSIMHostRequest, n)
	for i := range requests {
		requests[i] = StratumSIMHostRequest{Enabled: true, ExpectedMachineID: fmt.Sprint(i), SimulatorLabel: fmt.Sprintf("host-%d", i)}
	}
	return requests
}

func TestDatasetHostPoolBoundedParallelAndExactResults(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active, peak, started atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	results, err := reconcileStratumSIMDatasetHostPool(ctx, datasetPoolRequests(64), stratumSIMDatasetHostWorkers, func(ctx context.Context, req StratumSIMHostRequest) (StratumSIMHostResult, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		if started.Add(1) == stratumSIMDatasetHostWorkers {
			once.Do(func() { close(release) })
		}
		select {
		case <-release:
		case <-ctx.Done():
			return StratumSIMHostResult{}, ctx.Err()
		}
		return StratumSIMHostResult{MachineID: req.ExpectedMachineID, State: "Ready"}, nil
	})
	if err != nil || len(results) != 64 || peak.Load() != 20 || active.Load() != 0 {
		t.Fatalf("results=%d peak=%d active=%d error=%v", len(results), peak.Load(), active.Load(), err)
	}
	for _, req := range datasetPoolRequests(64) {
		if results[req.ExpectedMachineID].MachineID != req.ExpectedMachineID {
			t.Fatal("cross-host result")
		}
	}
}

func TestDatasetHostPoolFailureCancelsAndJoinsWorkers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var active, started atomic.Int32
	release := make(chan struct{})
	failure := errors.New("identity mismatch")
	_, err := reconcileStratumSIMDatasetHostPool(ctx, datasetPoolRequests(64), 8, func(ctx context.Context, req StratumSIMHostRequest) (StratumSIMHostResult, error) {
		active.Add(1)
		defer active.Add(-1)
		if started.Add(1) == 8 {
			close(release)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return StratumSIMHostResult{}, ctx.Err()
		}
		if req.ExpectedMachineID == "0" {
			return StratumSIMHostResult{}, failure
		}
		<-ctx.Done()
		return StratumSIMHostResult{}, ctx.Err()
	})
	if !errors.Is(err, failure) || started.Load() != 8 || active.Load() != 0 {
		t.Fatalf("started=%d active=%d error=%v", started.Load(), active.Load(), err)
	}
}

func TestDatasetHostPoolCancellationAndSerialOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := reconcileStratumSIMDatasetHostPool(ctx, datasetPoolRequests(8), 8, func(context.Context, StratumSIMHostRequest) (StratumSIMHostResult, error) {
		t.Error("cancelled pass scheduled a host")
		return StratumSIMHostResult{}, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	next := 0
	_, err = reconcileStratumSIMDatasetHostPool(context.Background(), datasetPoolRequests(8), 1, func(_ context.Context, req StratumSIMHostRequest) (StratumSIMHostResult, error) {
		if req.ExpectedMachineID != fmt.Sprint(next) {
			t.Error("serial order changed")
		}
		next++
		return StratumSIMHostResult{}, nil
	})
	if err != nil || next != 8 {
		t.Fatalf("next=%d error=%v", next, err)
	}
}

func TestDatasetDHCPGateSerializesAndCancels(t *testing.T) {
	if err := acquireStratumSIMDatasetDHCP(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- acquireStratumSIMDatasetDHCP(ctx) }()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("blocked acquisition error=%v", err)
	}
	<-stratumSIMDatasetDHCPGate
	if err := acquireStratumSIMDatasetDHCP(context.Background()); err != nil {
		t.Fatal(err)
	}
	<-stratumSIMDatasetDHCPGate
}

func TestDatasetHostBatchRejectsDuplicateIdentityBeforeWork(t *testing.T) {
	requests := datasetPoolRequests(2)
	requests[1].ExpectedMachineID = requests[0].ExpectedMachineID
	_, err := NewClient("").ReconcileStratumSIMDatasetHosts(context.Background(), &ClientCertificate{dryRun: true}, requests)
	if err == nil {
		t.Fatal("duplicate host accepted")
	}
}
