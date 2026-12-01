// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico

import (
	"context"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"net/http"
	"net/url"
	"time"
)

// WaitSiteRegistered waits for the real site-agent registration before Expected
// inventory writes. Kubernetes readiness alone does not establish REST readiness.
func (s *MachineFlowSession) WaitSiteRegistered(ctx context.Context, siteID string, protected []string) error {
	if siteID == "" {
		return fmt.Errorf("registered site identity is required")
	}
	for _, id := range protected {
		if id == siteID {
			return fmt.Errorf("refusing inventory in a protected site")
		}
	}
	if s.dryRun {
		return nil
	}
	if _, ok := ctx.Deadline(); !ok {
		return fmt.Errorf("site registration wait requires a bounded deadline")
	}
	previous := ""
	for {
		var site MachineFlowSite
		_, err := s.doJSON(ctx, "wait-site-registration", http.MethodGet, "/site/"+url.PathEscape(siteID), "/v2/org/{org}/nico/site/{siteId}", nil, []int{http.StatusOK}, &site)
		if err != nil {
			return err
		}
		if site.ID != siteID {
			return fmt.Errorf("registration readback belongs to another site")
		}
		if site.Status == "Registered" {
			return nil
		}
		if site.Status != "Pending" {
			return fmt.Errorf("site registration cannot proceed from status %q", site.Status)
		}
		if site.Status != previous {
			log.Notice("Waiting for NICo site-agent registration before inventory import")
			previous = site.Status
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("site registration not ready: %w", ctx.Err())
		case <-time.After(2 * time.Second):
		}
	}
}
