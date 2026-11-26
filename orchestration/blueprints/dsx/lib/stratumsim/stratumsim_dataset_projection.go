// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"

	dante_exec "github.com/nvidia/dante/src/dante/pkg/exec"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

type StratumSIMDatasetRESTHost struct {
	Label, ExpectedID, MachineID string
}

// WaitForStratumSIMDatasetRESTHosts verifies independent REST projections with
// bounded concurrency. It retries observations only, never registration.
func (s *MachineFlowSession) WaitForStratumSIMDatasetRESTHosts(ctx context.Context, siteID string, hosts []StratumSIMDatasetRESTHost, interval time.Duration) (map[string]string, error) {
	if siteID == "" || len(hosts) == 0 || interval <= 0 {
		return nil, fmt.Errorf("dataset REST projection requires a site, hosts and positive poll interval")
	}
	labels, expected, machines := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, host := range hosts {
		if host.Label == "" || host.ExpectedID == "" || host.MachineID == "" || labels[host.Label] || expected[host.ExpectedID] || machines[host.MachineID] {
			return nil, fmt.Errorf("dataset REST projection requires distinct nonempty host identities")
		}
		labels[host.Label], expected[host.ExpectedID], machines[host.MachineID] = true, true, true
	}
	result := map[string]string{}
	if s.dryRun {
		for _, host := range hosts {
			result[host.Label] = host.MachineID
		}
		return result, dante_exec.RecordActionEvent("nico plan dataset REST projection verification", map[string]any{"host_count": len(hosts), "site_id": siteID})
	}
	started := time.Now()
	var completed atomic.Int64
	err := forEachStratumSIMDatasetItem(ctx, len(hosts), func(ctx context.Context, index int) error {
		host := hosts[index]
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			expected, err := s.WaitForStratumSIMExpectedMachine(ctx, host.ExpectedID, interval)
			if err != nil {
				return fmt.Errorf("dataset REST host %s: %w", host.Label, err)
			}
			if expected.MachineID != "" {
				if expected.MachineID != host.MachineID {
					return fmt.Errorf("dataset REST Machine identity differs for %s", host.Label)
				}
				machine, _, err := s.GetMachine(ctx, expected.MachineID)
				if err != nil && !nico.IsRetryableMachineFlowReadError(err) {
					return err
				}
				if err == nil {
					if machine.ID != host.MachineID || machine.SiteID != siteID {
						return fmt.Errorf("dataset REST Machine identity differs for %s", host.Label)
					}
					switch strings.ToLower(strings.TrimSpace(machine.Status)) {
					case "ready", "reset", "inuse":
						count := completed.Add(1)
						if count%64 == 0 || count == int64(len(hosts)) {
							log.Notice("Dataset REST projection progress", "verified_hosts", count, "selected_hosts", len(hosts), "workers", datasetWorkers(ctx, stratumSIMDatasetIOWorkers, 64), "elapsed_seconds", time.Since(started).Seconds())
						}
						return nil
					}
				}
			}
			select {
			case <-ctx.Done():
				return fmt.Errorf("wait for dataset REST Machine %s: %w", host.Label, ctx.Err())
			case <-ticker.C:
			}
		}
	})
	if err != nil {
		return nil, err
	}
	for _, host := range hosts {
		result[host.Label] = host.MachineID
	}
	return result, nil
}
