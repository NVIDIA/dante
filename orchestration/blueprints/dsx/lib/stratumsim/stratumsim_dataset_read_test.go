// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
)

func TestDatasetLeaseReadRecoversRepeatedTimeouts(t *testing.T) {
	var reads, health atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Error("lease recovery mutated state")
		}
		if r.URL.Path == "/api/v1/health" {
			health.Add(1)
			fmt.Fprint(w, `{"success":true,"data":{}}`)
			return
		}
		if reads.Add(1) <= 3 {
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"success":true,"data":{"leases":[{"equipment":"host-a"}]}}`)
	}))
	defer server.Close()
	policy := stratumSIMDatasetReadPolicy{budget: time.Second, requestTimeout: 20 * time.Millisecond, healthTimeout: 100 * time.Millisecond, retryDelay: time.Millisecond}
	leases, err := stratumSIMDatasetLeaseReadWithPolicy(context.Background(), server.URL, "hosts", policy)
	if err != nil || len(leases) != 1 || leases[0].Equipment != "host-a" || reads.Load() != 4 || health.Load() != 3 {
		t.Fatalf("leases=%v reads=%d health=%d err=%v", leases, reads.Load(), health.Load(), err)
	}
}

func TestDatasetLeaseReadFailsFastOnPermanentErrors(t *testing.T) {
	for _, mode := range []string{"unauthorized", "missing", "malformed", "rejected"} {
		t.Run(mode, func(t *testing.T) {
			var reads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reads.Add(1)
				switch mode {
				case "unauthorized":
					w.WriteHeader(401)
				case "missing":
					w.WriteHeader(404)
				case "malformed":
					fmt.Fprint(w, `not-json`)
				case "rejected":
					fmt.Fprint(w, `{"success":false,"error":"not allowed"}`)
				}
			}))
			defer server.Close()
			_, err := stratumSIMDatasetLeaseRead(context.Background(), server.URL, "hosts")
			if err == nil || reads.Load() != 1 || strings.Contains(err.Error(), "after rollout") {
				t.Fatalf("reads=%d err=%v", reads.Load(), err)
			}
		})
	}
}

func TestDatasetLeaseReadCancellationAndBudget(t *testing.T) {
	var reads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		<-r.Context().Done()
	}))
	defer server.Close()
	policy := stratumSIMDatasetReadPolicy{budget: 70 * time.Millisecond, requestTimeout: 20 * time.Millisecond, healthTimeout: 10 * time.Millisecond, retryDelay: time.Millisecond}
	for _, parentDeadline := range []bool{false, true} {
		ctx := context.Background()
		cancel := func() {}
		if parentDeadline {
			ctx, cancel = context.WithTimeout(ctx, 10*time.Millisecond)
		}
		started := time.Now()
		_, err := stratumSIMDatasetLeaseReadWithPolicy(ctx, server.URL, "hosts", policy)
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second || !strings.Contains(err.Error(), "dataset DHCP lease read hosts exhausted recovery") {
			t.Fatalf("budget/cause lost: %v", err)
		}
	}
	before := reads.Load()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := stratumSIMDatasetLeaseRead(ctx, server.URL, "hosts")
	if !errors.Is(err, context.Canceled) || reads.Load() != before {
		t.Fatalf("cancelled read performed IO: %v", err)
	}
	_, err = stratumSIMDatasetLeaseRead(context.Background(), server.URL, "../foreign")
	if err == nil || reads.Load() != before {
		t.Fatal("invalid network performed IO")
	}
}

func TestDatasetLeaseReadRetryClassification(t *testing.T) {
	for _, status := range []int{408, 429, 500, 502, 503, 504} {
		if !retryableStratumSIMDatasetRead(&stratumSIMNativeHTTPError{status: status}) {
			t.Fatalf("transient status %d rejected", status)
		}
	}
	for _, err := range []error{io.EOF, io.ErrUnexpectedEOF, &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}, syscall.ECONNRESET, syscall.EPIPE} {
		if !retryableStratumSIMDatasetRead(fmt.Errorf("wrapped: %w", err)) {
			t.Fatalf("transient transport rejected: %v", err)
		}
	}
	if retryableStratumSIMDatasetRead(context.Canceled) || retryableStratumSIMDatasetRead(&stratumSIMNativeHTTPError{status: 403}) {
		t.Fatal("permanent failure retried")
	}
}

func TestDatasetLeaseReadDryRun(t *testing.T) {
	previous := dante_exec.DefaultExecMode
	dante_exec.DefaultExecMode = "dry-run"
	defer func() { dante_exec.DefaultExecMode = previous }()
	if _, err := stratumSIMDatasetLeaseRead(context.Background(), "http://127.0.0.1:1", "hosts"); err != nil {
		t.Fatal(err)
	}
}

func TestDatasetLeaseReadAfterImportDoesNotReplayAcquisition(t *testing.T) {
	var imports, acquisitions, reads, health atomic.Int32
	req := datasetLeaseTestRequest()
	lease := StratumSIMNativeLease{Equipment: req.SimulatorLabel, Interface: stratumSIMBootInterface, Network: req.HostNetworkName, MAC: req.Identity.HostMACAddress, Address: "198.18.0.5", State: "dhcp_bound", Source: "external_import", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			health.Add(1)
			fmt.Fprint(w, `{"success":true,"data":{}}`)
			return
		}
		if r.Method == http.MethodPost {
			imports.Add(1)
			fmt.Fprint(w, `{"success":true,"data":{"imported":1,"rejected":0}}`)
			return
		}
		n := reads.Add(1)
		if n == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		leases := []StratumSIMNativeLease{}
		if imports.Load() > 0 {
			leases = append(leases, lease)
		}
		json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{"leases": leases}})
	}))
	defer server.Close()
	req.NativeEndpoint = server.URL
	result, err := (Client{remote: true}).ensureStratumSIMDatasetHostLeases(context.Background(), []StratumSIMHostRequest{req}, func([]StratumSIMHostRequest) ([]map[string]any, error) {
		acquisitions.Add(1)
		return []map[string]any{{"mac": req.Identity.HostMACAddress}}, nil
	})
	if err != nil || len(result) != 1 || imports.Load() != 1 || acquisitions.Load() != 1 || reads.Load() != 3 || health.Load() != 1 {
		t.Fatalf("result=%v imports=%d acquisitions=%d reads=%d health=%d err=%v", result, imports.Load(), acquisitions.Load(), reads.Load(), health.Load(), err)
	}
}
