// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"io"
	"net/http"
	"time"
)

func (c Client) request(ctx context.Context, method, url string, payload any) (map[string]any, error) {
	var body io.Reader
	if payload != nil {
		b, e := json.Marshal(payload)
		if e != nil {
			return nil, e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, url, body)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	res, e := c.HTTP.Do(req)
	if e != nil {
		return nil, fmt.Errorf("the Scout API request failed; inspect persisted state before retry")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("the Scout API returned HTTP %d", res.StatusCode)
	}
	var out map[string]any
	e = json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&out)
	if e != nil {
		return nil, fmt.Errorf("invalid Scout API response")
	}
	return out, nil
}

func (c Client) loadScoutConfig(ctx context.Context, url string, payload any) (map[string]any, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) <= 0 {
		return nil, fmt.Errorf("Scout configuration submission requires an active workflow deadline")
	}
	// Loading a fleet admits its sessions before replying. The ordinary short
	// read timeout can interrupt this operation after only part of the fleet.
	client := *c.HTTP
	client.Timeout = time.Until(deadline)
	if transport, ok := client.Transport.(*http.Transport); ok {
		copyTransport := transport.Clone()
		copyTransport.ResponseHeaderTimeout = client.Timeout
		client.Transport = copyTransport
		defer copyTransport.CloseIdleConnections()
	}
	c.HTTP = &client
	return c.request(ctx, http.MethodPost, url, payload)
}

func (c Client) scout(ctx context.Context, r Request, p plan) (int, error) {
	raw, e := c.Kube.Kubectl(ctx, nil, "-n", r.Namespace, "get", "pods", "-l", "dante.nvidia.com/simulator-fleet="+r.Name, "-o", "json")
	if e != nil {
		return 0, e
	}
	var pods map[string]any
	if json.Unmarshal(raw, &pods) != nil {
		return 0, fmt.Errorf("invalid Core Pod response")
	}
	active := []map[string]any{}
	for _, v := range array(pods["items"]) {
		pod := obj(v)
		if obj(pod["metadata"])["deletionTimestamp"] == nil {
			active = append(active, pod)
		}
	}
	if len(active) != 1 {
		return 0, fmt.Errorf("expected one active Core Pod for source-bound Scout")
	}
	ip := str(obj(active[0]["status"])["podIP"])
	if ip == "" {
		return 0, fmt.Errorf("the Core Pod has no address")
	}
	base := "http://" + ip + ":8088"
	expected := map[string]bool{}
	equipment := []any{}
	for _, d := range p.Devices {
		if d.HostIP == "" {
			continue
		}
		expected[d.Label] = true
		equipment = append(equipment, map[string]any{"label": d.Label, "name": d.Label, "type": "load-simulator", "protocols": []any{}, "management_interfaces": []any{map[string]any{"id": "host", "network": "fleet-scout", "mac": d.HostMAC, "assignment": map[string]any{"type": "static", "address": d.HostIP}}}, "forge_discovery": map[string]any{"endpoint": "https://" + r.CoreService + "." + r.Namespace + ".svc.cluster.local:1079", "root_ca_path": "/trust/core-ca.pem", "source_interface": "host", "product_serial": d.Serial}})
	}
	status, e := c.request(ctx, "GET", base+"/api/v1/forge-discovery/status", nil)
	if e != nil {
		return 0, e
	}
	sessions := array(obj(status["data"])["sessions"])
	markerName := r.Name + "-enrollment"
	marker, e := c.Kube.Get(ctx, r.Namespace, "configmap", markerName)
	if e != nil {
		return 0, e
	}
	if e = own(marker, r); e != nil {
		return 0, e
	}
	if len(sessions) == 0 {
		if marker != nil {
			return 0, fmt.Errorf("prior Scout submission has no sessions; inspect persistent Scout state before explicit recovery, registration was not replayed")
		}
		if _, e = c.request(ctx, http.MethodPut, base+"/api/v1/settings", map[string]any{"http_api_request_timeout_secs": r.TimeoutSeconds}); e != nil {
			return 0, fmt.Errorf("could not configure the owned Scout server's fleet submission deadline: %w", e)
		}
		marker = map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, markerName, r.Namespace), "data": map[string]any{"fingerprint": p.Fingerprint, "phase": "submitting"}}
		// Create, never apply: two concurrent invocations cannot both submit.
		data, _ := json.Marshal(marker)
		if _, e = c.Kube.Kubectl(ctx, data, "create", "-f", "-"); e != nil {
			return 0, e
		}
		config := map[string]any{"name": "DANTE simulator fleet " + r.Name, "version": "1.0", "management_networks": []any{map[string]any{"label": "fleet-scout", "family": "ipv4", "cidr": r.HostNetwork}}, "equipment": equipment}
		response, e := c.loadScoutConfig(ctx, base+"/api/v1/config/load", config)
		if e != nil {
			return 0, e
		}
		if response["success"] != true {
			return 0, fmt.Errorf("the Scout configuration was not accepted; inspect persisted state before retry")
		}
	} else if marker == nil || obj(marker["data"])["fingerprint"] != p.Fingerprint {
		return 0, fmt.Errorf("existing Scout sessions do not have this deployment's enrollment marker")
	}
	for {
		status, e = c.request(ctx, "GET", base+"/api/v1/forge-discovery/status", nil)
		if e != nil {
			return 0, e
		}
		data := obj(status["data"])
		if len(array(data["unsupported_sessions"])) > 0 {
			return 0, fmt.Errorf("the Scout image does not support the selected fleet")
		}
		sessions = array(data["sessions"])
		seen := map[string]bool{}
		succeeded := 0
		for _, raw := range sessions {
			s := obj(raw)
			label := str(s["equipment"])
			if !expected[label] || seen[label] {
				return 0, fmt.Errorf("the Scout returned an unexpected or duplicate session")
			}
			seen[label] = true
			if s["state"] == "failed" {
				return 0, fmt.Errorf("the Scout failed for %s; inspect simulator logs; no registration replayed", label)
			}
			if s["state"] == "succeeded" && s["certificate_received"] == true && str(s["machine_id"]) != "" {
				succeeded++
			}
		}
		log.Notice(fmt.Sprintf("Simulator Scout: %d/%d registered with machine certificates; Ready is not verified", succeeded, len(expected)))
		if succeeded == len(expected) {
			return succeeded, nil
		}
		select {
		case <-ctx.Done():
			return succeeded, ctx.Err()
		case <-time.After(10 * time.Second):
		}
	}
}

// Connect reconciles networking and expected bindings before allowing the
// upstream Scout to run. It does not execute or acknowledge machine cleanup.
func (c Client) Connect(ctx context.Context, r Request, s stratumsim.Result) (Result, error) {
	result := Result{SiteID: r.SiteID, Planned: c.DryRun}
	if e := ValidateRequest(r, s, c.DryRun); e != nil {
		return result, e
	}
	if c.DryRun {
		result.Devices = len(s.Devices)
		return result, nil
	}
	if c.Kube == nil || c.HTTP == nil || c.RPC == nil {
		return result, fmt.Errorf("fleet enrollment requires cluster, HTTP and authenticated Core clients")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(r.TimeoutSeconds)*time.Second)
	defer cancel()
	p, e := c.makePlan(ctx, r, s)
	if e != nil {
		return result, e
	}
	result.Devices = len(p.Devices)
	for _, d := range p.Devices {
		if d.HostIP != "" {
			result.Machines++
		}
	}
	dep, config, e := c.preflight(ctx, r, p)
	if e != nil {
		return result, e
	}
	rms, e := c.preflightRMS(ctx, r, p)
	if e != nil {
		return result, e
	}
	creates, updates, e := c.enrollmentPlan(ctx, r, p)
	if e != nil {
		return result, e
	}
	if e = c.install(ctx, r, p, dep, config); e != nil {
		return result, e
	}
	if e = c.installRMS(ctx, r, p, rms); e != nil {
		return result, e
	}
	if e = c.enroll(ctx, creates, updates); e != nil {
		return result, e
	}
	if e = c.waitOwnership(ctx, p); e != nil {
		return result, e
	}
	result.Registered, e = c.scout(ctx, r, p)
	return result, e
}
