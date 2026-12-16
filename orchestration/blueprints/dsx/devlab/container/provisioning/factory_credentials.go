// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
)

// A new simulator runtime can restore factory passwords while NICo retains
// earlier rotated records. Verify actual BMC authentication before reconciling
// those per-MAC records. Rotated devices rejecting the factory password are
// preserved. This runs only after the owned site and complete plan preflight.
func (c Client) reconcileFactoryCredentials(ctx context.Context, r Request, p plan) error {
	if r.ReconcileFactoryCredentials == nil || !*r.ReconcileFactoryCredentials || c.DryRun {
		return nil
	}
	if c.HTTP == nil || c.ReconcileBMCCredentials == nil || c.RPC == nil {
		return fmt.Errorf("factory credential reconciliation requires authenticated clients")
	}
	client := *c.HTTP
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport = transport.Clone()
		// These exact simulator listeners use their model's self-signed BMC certs.
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
		client.Transport = transport
		defer transport.CloseIdleConnections()
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// Read terminal recovery states before writes. ClearError restarts BMC
	// preingestion, so never issue it for a healthy or progressing endpoint.
	observed, err := c.RPC(ctx, "GetSiteExplorationReport", map[string]any{})
	if err != nil {
		return err
	}
	failed := map[string]bool{}
	for _, raw := range array(observed["endpoints"]) {
		endpoint := obj(raw)
		state := strings.ToLower(str(endpoint["preingestionState"]))
		failed[str(endpoint["address"])] = strings.Contains(state, "failed") || explorationErrorType(str(obj(endpoint["report"])["lastExplorationError"])) == "AvoidLockout"
	}
	verified := []device{}
	for _, d := range p.Devices {
		// A fresh or progressing endpoint can rotate between a successful
		// factory probe and a later write. Stock NICo owns that transition.
		if directBMC(r, d) || !failed[d.IP] {
			continue
		}
		address := p.bmcAddress(d.Label)
		ip := net.ParseIP(address)
		if ip == nil || !ip.IsPrivate() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || d.Port < 1 || d.Port > 65535 {
			return fmt.Errorf("factory verification requires an observed simulator BMC address")
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+net.JoinHostPort(address, strconv.Itoa(d.Port))+"/redfish/v1/Chassis", nil)
		if err != nil {
			return fmt.Errorf("invalid simulator BMC authentication target")
		}
		// ServiceRoot can be public. Require an authentication challenge on
		// this protected collection before treating a 200 as credential proof.
		challenge, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("factory authentication challenge failed for %s", d.Label)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(challenge.Body, 65536))
		challenge.Body.Close()
		if challenge.StatusCode != http.StatusUnauthorized {
			return fmt.Errorf("simulator BMC did not require authentication for %s; credentials preserved", d.Label)
		}
		request.SetBasicAuth(r.FactoryBMCUsername, r.FactoryBMCPassword)
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("factory authentication could not be verified for %s; credentials preserved", d.Label)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 65536))
		response.Body.Close()
		switch response.StatusCode {
		case http.StatusOK:
			verified = append(verified, d)
		case http.StatusUnauthorized: // An already rotated BMC is left untouched.
		default:
			return fmt.Errorf("factory authentication returned HTTP %d for %s; credentials preserved", response.StatusCode, d.Label)
		}
	}
	// Finish every authentication check before the first credential write.
	for _, d := range verified {
		if err := c.ReconcileBMCCredentials(ctx, []nico.BMCRootCredential{{MACAddress: d.MAC, Username: r.FactoryBMCUsername, Password: r.FactoryBMCPassword}}); err != nil {
			return err
		}
		if _, err := c.RPC(ctx, "ClearSiteExplorationError", map[string]any{"ipAddress": d.IP}); err != nil {
			return err
		}
	}
	return nil
}
