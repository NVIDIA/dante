// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/nvidia/dante/src/dante/pkg/log"
	"golang.org/x/sync/errgroup"
	"net"
	"strconv"
)

// Pod endpoints are observations, not durable addresses. Callers must refresh
// them after Pod replacement; this mode does not provide NICo DHCP discovery.
func (c *EquipmentClient) publishPodPorts(ctx context.Context, req Request, dataset, selection string, result Result) (Result, error) {
	data, err := c.kube.Kubectl(ctx, nil, "--namespace", req.Namespace, "get", "pods", "--selector", instanceKey+"="+req.Name, "--output", "json")
	if err != nil {
		return Result{}, err
	}
	var pods struct {
		Items []struct {
			Metadata struct {
				Namespace         string  `json:"namespace"`
				DeletionTimestamp *string `json:"deletionTimestamp"`
			} `json:"metadata"`
			Status struct {
				PodIP      string `json:"podIP"`
				Phase      string `json:"phase"`
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	if json.Unmarshal(data, &pods) != nil || len(pods.Items) != 1 {
		return Result{}, fmt.Errorf("pod-ports requires exactly one simulator Pod")
	}
	pod := pods.Items[0]
	ready := false
	for _, condition := range pod.Status.Conditions {
		if condition.Type == "Ready" && condition.Status == "True" {
			ready = true
		}
	}
	if pod.Metadata.Namespace != req.Namespace || pod.Metadata.DeletionTimestamp != nil || !ready || net.ParseIP(pod.Status.PodIP) == nil {
		return Result{}, fmt.Errorf("simulator Pod has no ready routable address")
	}
	result.EndpointMode = "pod-ports"
	addresses := map[string]bool{}
	for i := range result.Devices {
		for _, endpoint := range []*Endpoint{result.Devices[i].BMC, result.Devices[i].NVOS} {
			if endpoint == nil {
				continue
			}
			endpoint.Service = ""
			endpoint.DNSName = ""
			endpoint.Address = pod.Status.PodIP
			for j := range endpoint.Ports {
				endpoint.Ports[j].Port = endpoint.Ports[j].TargetPort
				addresses[net.JoinHostPort(endpoint.Address, strconv.Itoa(endpoint.Ports[j].Port))] = true
			}
		}
	}
	log.Info("Verifying native StratumSIM ports", "listeners", len(addresses), "pod_ip", pod.Status.PodIP)
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(8)
	for address := range addresses {
		address := address
		group.Go(func() error {
			conn, err := c.kube.DialContext(gctx, "tcp", address)
			if err != nil {
				return fmt.Errorf("native simulator listener %s is unreachable: %w", address, err)
			}
			return conn.Close()
		})
	}
	if err := group.Wait(); err != nil {
		return Result{}, err
	}
	if err := c.kube.Apply(ctx, stateMap(req, dataset, selection, []string{req.Name + "-api"}, result)); err != nil {
		return Result{}, err
	}
	return result, nil
}
