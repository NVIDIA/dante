// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"syscall"
	"time"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type stratumSIMDatasetReadPolicy struct {
	budget, requestTimeout, healthTimeout, retryDelay time.Duration
}

func stratumSIMDatasetLeaseRead(ctx context.Context, endpoint, network string) ([]StratumSIMNativeLease, error) {
	return stratumSIMDatasetLeaseReadWithPolicy(ctx, endpoint, network, stratumSIMDatasetReadPolicy{
		budget: 5 * time.Minute, requestTimeout: 30 * time.Second,
		healthTimeout: 5 * time.Second, retryDelay: 2 * time.Second,
	})
}

// Only lease observations are retried, within both the phase and read budgets.
// A failed post-import read never replays the acknowledged DHCP exchange/import.
func stratumSIMDatasetLeaseReadWithPolicy(ctx context.Context, endpoint, network string, policy stratumSIMDatasetReadPolicy) ([]StratumSIMNativeLease, error) {
	if !validKubernetesName(network) {
		return nil, fmt.Errorf("dataset lease read requires an exact network name")
	}
	if dante_exec.DefaultExecMode == "dry-run" {
		return nil, dante_exec.RecordActionEvent("nico plan dataset lease read recovery", map[string]any{"network": network})
	}
	ctx, cancel := context.WithTimeout(ctx, policy.budget)
	defer cancel()
	started := time.Now()
	path := "/api/v1/management-networks/" + network + "/leases"
	var lastErr error
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("dataset DHCP lease read %s exhausted recovery after %s (last read: %v): %w", network, time.Since(started).Round(time.Millisecond), lastErr, ctx.Err())
		}
		var result struct {
			Leases []StratumSIMNativeLease `json:"leases"`
		}
		// One request per iteration, not the native client's nested retry loop.
		lastErr = stratumSIMNativeJSONWithLimits(ctx, endpoint, http.MethodGet, path, nil, &result, policy.requestTimeout, 4<<20)
		if lastErr == nil {
			if attempt > 1 {
				log.Notice("Dataset DHCP lease read recovered", "network", network, "attempts", attempt, "elapsed_seconds", time.Since(started).Seconds())
			}
			return result.Leases, nil
		}
		if ctx.Err() != nil {
			continue
		}
		if !retryableStratumSIMDatasetRead(lastErr) {
			return nil, fmt.Errorf("dataset DHCP lease read %s: %w", network, lastErr)
		}
		// This probes the same complete DANTE -> SSH -> Service -> pod path.
		// Failure is diagnostic, not proof the pod crashed. Do not restart pods
		// or shared forwards in response to an ambiguous network timeout.
		health := "ok"
		if err := stratumSIMNativeJSONWithLimits(ctx, endpoint, http.MethodGet, "/api/v1/health", nil, nil, policy.healthTimeout, 1<<20); err != nil {
			health = err.Error()
		}
		log.Warn("Dataset DHCP lease read retry", "network", network, "attempt", attempt, "elapsed_seconds", time.Since(started).Seconds(), "read_error", lastErr, "forwarded_health", health)
		timer := time.NewTimer(policy.retryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

func retryableStratumSIMDatasetRead(err error) bool {
	var status *stratumSIMNativeHTTPError
	if errors.As(err, &status) {
		switch status.status {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var networkError net.Error
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		(errors.As(err, &networkError) && networkError.Timeout())
}
