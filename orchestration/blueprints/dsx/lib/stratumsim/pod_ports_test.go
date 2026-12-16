// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stratumsim

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
)

type podKubernetes struct {
	*fakeKubernetes
	address, namespace string
	mu                 sync.Mutex
}

func (f *podKubernetes) Kubectl(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	for _, arg := range args {
		if arg == "pods" {
			return json.Marshal(map[string]any{"items": []any{map[string]any{"metadata": map[string]any{"namespace": f.namespace}, "status": map[string]any{"podIP": f.address, "phase": "Running", "conditions": []any{map[string]string{"type": "Ready", "status": "True"}}}}}})
		}
	}
	return f.fakeKubernetes.Kubectl(ctx, input, args...)
}
func (f *podKubernetes) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fakeKubernetes.DialContext(ctx, network, address)
}
func TestPodPortsRefreshesAddressWithoutDeviceServices(t *testing.T) {
	c, k, _, req := testClient(t)
	req = normalize(req)
	req.EndpointMode = "pod-ports"
	p := &podKubernetes{fakeKubernetes: k, address: "10.1.1.2", namespace: req.Namespace}
	c.kube = p
	first, err := c.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.EndpointMode != "pod-ports" || first.Devices[0].BMC.Address != p.address || first.Devices[0].BMC.Ports[0].Port != 30101 {
		t.Fatalf("incorrect native endpoint: %+v", first)
	}
	for _, obj := range k.applied {
		if obj["kind"] == "Service" && objectMap(obj["metadata"])["name"] != req.Name+"-api" {
			t.Fatal("created a per-device Service")
		}
	}
	p.address = "10.1.1.3"
	second, err := c.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if second.Devices[0].BMC.Address != p.address || second.Devices[0].BMC.Service != "" || second.Devices[0].BMC.DNSName != "" {
		t.Fatal("published stale or fictitious service endpoint")
	}
}

func TestMetadataHandoffPreservesSimulatorAndReturnsOnlyObservedPorts(t *testing.T) {
	c, k, _, req := testClient(t)
	req = normalize(req)
	req.EndpointMode = "metadata"
	for range 2 {
		got, err := c.Deploy(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got.EndpointMode != "metadata" || got.APIURL != "" || len(got.Devices) != 2 || got.Devices[0].BMC.Ports[0].TargetPort != 30101 || got.Devices[1].NVOS.DNSName != "" {
			t.Fatalf("unexpected handoff: %+v", got)
		}
		if k.objects[objectKey(req.Namespace, "Deployment", req.Name)] == nil || k.objects[objectKey(req.Namespace, "Service", req.Name+"-api")] == nil || len(k.deleted) != 0 {
			t.Fatal("metadata handoff must preserve the simulator Deployment and API Service")
		}
		if len(k.dials) != 0 {
			t.Fatal("metadata handoff should not probe device endpoints")
		}
		if k.objects[objectKey(req.Namespace, "ConfigMap", req.Name+"-state")] == nil {
			t.Fatal("missing metadata checkpoint")
		}
	}
}
