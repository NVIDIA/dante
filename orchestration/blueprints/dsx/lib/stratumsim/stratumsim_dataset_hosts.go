// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

const stratumSIMDatasetHostWorkers = 20

// ReconcileStratumSIMDatasetHosts reads the linked inventory once per pass,
// then validates each host's live machine snapshot and independent Scout state.
// Hosts run in a bounded pool. DHCP batches retain exclusive relay ownership;
// the stress profile multiplexes bounded exchanges within each batch.
func (c Client) ReconcileStratumSIMDatasetHosts(ctx context.Context, certificate *ClientCertificate, requests []StratumSIMHostRequest) (map[string]StratumSIMHostResult, error) {
	results := map[string]StratumSIMHostResult{}
	if len(requests) == 0 {
		return results, nil
	}
	identities := make([]nico.ExpectedMachineLinkIdentity, 0, len(requests))
	seen := map[string]bool{}
	for _, req := range requests {
		if !req.Enabled || req.ExpectedMachineID == "" || seen[req.ExpectedMachineID] {
			return results, fmt.Errorf("dataset Scout batch requires distinct enabled host identities")
		}
		seen[req.ExpectedMachineID] = true
		identities = append(identities, nico.ExpectedMachineLinkIdentity{ExpectedMachineID: req.ExpectedMachineID})
	}
	if certificate == nil {
		return results, fmt.Errorf("dataset Scout batch requires a certificate")
	}
	// Do not overlap passes using the same per-host Scout sessions.
	certificate.stratumSIMPassMu.Lock()
	defer certificate.stratumSIMPassMu.Unlock()
	if err := ctx.Err(); err != nil {
		return results, err
	}
	if !certificate.dryRun && dante_exec.DefaultExecMode != "dry-run" {
		links, err := c.GetExpectedMachineLinks(ctx, certificate, nico.ExpectedMachineLinksRequest{ExpectedMachines: identities})
		if err != nil {
			return results, err
		}
		c.datasetLinks = map[string]nico.LinkedExpectedMachine{}
		for _, link := range links {
			c.datasetLinks[link.ExpectedMachineID] = link
		}
		ids := []string{}
		for _, req := range requests {
			if link, ok := c.datasetLinks[req.ExpectedMachineID]; ok && link.MachineID != "" {
				ids = append(ids, link.MachineID)
			}
		}
		c.datasetSnapshots, err = c.GetStratumSIMDatasetSnapshots(ctx, certificate, ids)
		if err != nil {
			return results, err
		}
		// Only hosts eligible for Scout enrollment and without a session need
		// DHCP. Validate linked and live identities before any batch mutation.
		pending := []StratumSIMHostRequest{}
		for _, req := range requests {
			link := c.datasetLinks[req.ExpectedMachineID]
			if link.MachineID == "" {
				continue
			}
			var machine struct {
				State string `json:"state"`
				BMC   struct {
					IP  string `json:"ip"`
					MAC string `json:"mac"`
				} `json:"bmc_info"`
			}
			if err := json.Unmarshal(c.datasetSnapshots[link.MachineID], &machine); err != nil {
				return results, err
			}
			if !strings.EqualFold(link.BMCMACAddress, req.Identity.BMCMACAddress) || link.ChassisSerialNumber != req.Identity.ExpectedSerialNumber || link.ExploredEndpointAddress != req.BMCIPAddress || machine.BMC.IP != req.BMCIPAddress || !strings.EqualFold(machine.BMC.MAC, req.Identity.BMCMACAddress) {
				return results, fmt.Errorf("dataset DHCP batch identity mismatch for %s", req.SimulatorLabel)
			}
			certificate.stratumSIMHostsMu.Lock()
			session := certificate.stratumSIMHosts[req.ExpectedMachineID]
			certificate.stratumSIMHostsMu.Unlock()
			if req.DatasetNamespace != "" && session == nil && stratumSIMHostNeedsScout(machine.State) && (!strings.HasPrefix(link.MachineID, "fm100p") || strings.Contains(machine.State, "WaitingForDiscovery")) && !strings.Contains(machine.State, "PollingLockdownStatus") {
				pending = append(pending, req)
			}
		}
		c.datasetLeases, err = c.EnsureStratumSIMDatasetHostLeases(ctx, pending)
		if err != nil {
			return results, err
		}
	}
	workers := datasetWorkers(ctx, stratumSIMDatasetHostWorkers, 64)
	if certificate.dryRun || dante_exec.DefaultExecMode == "dry-run" {
		workers = 1 // Keep dry-run action recording deterministic.
	}
	return reconcileStratumSIMDatasetHostPool(ctx, requests, workers, func(ctx context.Context, req StratumSIMHostRequest) (StratumSIMHostResult, error) {
		return c.ReconcileStratumSIMHost(ctx, certificate, req)
	})
}

// On failure, stop scheduling hosts, cancel in-flight RPCs, and join every
// worker before returning. Never replay an uncertain mutation automatically.
func reconcileStratumSIMDatasetHostPool(ctx context.Context, requests []StratumSIMHostRequest, workers int, reconcile func(context.Context, StratumSIMHostRequest) (StratumSIMHostResult, error)) (map[string]StratumSIMHostResult, error) {
	results := map[string]StratumSIMHostResult{}
	if workers < 1 {
		return results, fmt.Errorf("dataset Scout worker count must be positive")
	}
	parent := ctx
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	var firstErr error
	next, completed := 0, 0
	started := time.Now()
	for range min(workers, len(requests)) {
		wg.Go(func() {
			for {
				mu.Lock()
				if ctx.Err() != nil || next == len(requests) {
					mu.Unlock()
					return
				}
				req := requests[next]
				next++
				mu.Unlock()
				result, err := reconcile(ctx, req)
				mu.Lock()
				results[req.ExpectedMachineID] = result
				if err != nil && firstErr == nil {
					firstErr = fmt.Errorf("dataset host %s: %w", req.SimulatorLabel, err)
					cancel()
				}
				completed++
				if err == nil && (completed%32 == 0 || completed == len(requests)) {
					log.Notice("Dataset Scout pass progress", "observed_hosts", completed, "selected_hosts", len(requests), "workers", workers, "elapsed_seconds", time.Since(started).Seconds())
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if firstErr != nil {
		return results, firstErr
	}
	return results, parent.Err()
}
