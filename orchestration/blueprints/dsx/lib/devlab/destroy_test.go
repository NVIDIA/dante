// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
	"testing"
)

func TestDetachSharedDeployment(t *testing.T) {
	name := "workshop-fleet"
	entries := func(names ...string) []any {
		var result []any
		for _, n := range names {
			result = append(result, map[string]any{"name": n})
		}
		return result
	}
	spec := map[string]any{"containers": entries("nico-api", name+"-devlab", "external"), "initContainers": entries(name+"-init", "platform-init"), "volumes": entries(name+"-state", "platform-state"), "hostAliases": []any{map[string]any{"ip": "127.0.0.1", "hostnames": []any{"nico-api.nico-system.svc.cluster.local", "other.local"}}}}
	meta := map[string]any{"labels": map[string]any{ownerKey: name}}
	template := map[string]any{"metadata": map[string]any{"labels": map[string]any{ownerKey: name, proxyKey: name, "keep": "yes"}}, "spec": spec}
	dep := map[string]any{"metadata": meta, "spec": map[string]any{"template": template}}
	target := types.Target{Name: name, Namespace: "nico-system", CoreService: "nico-api"}
	if _, err := detachDeployment(dep, types.Target{Name: "foreign"}, true); err == nil {
		t.Fatal("adopted foreign deployment")
	}
	changed, err := detachDeployment(dep, target, true)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if len(array(spec["containers"])) != 2 || obj(array(spec["containers"])[1])["name"] != "external" || len(array(spec["volumes"])) != 1 || len(array(spec["initContainers"])) != 1 {
		t.Fatal(spec)
	}
	if got := array(obj(array(spec["hostAliases"])[0])["hostnames"]); len(got) != 1 || got[0] != "other.local" {
		t.Fatal(got)
	}
	if changed, err = detachDeployment(dep, target, true); err != nil || changed {
		t.Fatal("retry changed deployment", err)
	}
}
func TestDevlabContainerSlot(t *testing.T) {
	runtime := Container("registry/devlab", nil, nil, nil)
	if runtime["name"] != "devlab" {
		t.Fatal("unexpected runtime name", runtime["name"])
	}
	containers := []any{runtime}
	if err := CheckContainerSlot(containers, "fleet", "fleet"); err != nil {
		t.Fatal(err)
	}
	if CheckContainerSlot(containers, "other", "fleet") == nil {
		t.Fatal("accepted another fleet's runtime")
	}
	runtime["command"] = []any{"/usr/bin/unrelated"}
	if CheckContainerSlot(containers, "fleet", "fleet") == nil {
		t.Fatal("accepted an unrelated container")
	}
}

func TestDetachValidatesDryRunTarget(t *testing.T) {
	c := Client{DryRun: true}
	target := types.Target{Name: "fleet", Namespace: "core", CoreDeployment: "core-api", CoreService: "core-api", SiteID: "bfbdec5e-daa8-4fed-83d3-994fe39d017f", AgentNamespace: "rest", AgentConfigMap: "agent", RMSNamespace: "rms", SimulatorNamespace: "sim", SimulatorName: "hardware"}
	if e := c.Detach(context.Background(), target); e != nil {
		t.Fatal(e)
	}
	target.SimulatorNamespace = target.Namespace
	if e := c.Detach(context.Background(), target); e == nil {
		t.Fatal("accepted overlapping namespaces")
	}
}

func TestNativeComputeLeavesOnlyTheFleetAccessoryProxy(t *testing.T) {
	proxy := map[string]any{"name": ContainerName, "command": []any{"/usr/local/bin/dsx-scout"},
		"args":         []any{"proxy", "--config", "/fleet/routes.json", "--publish-on", "$(POD_IP)"},
		"volumeMounts": []any{map[string]any{"name": "fleet", "mountPath": "/fleet"}}}
	if err := CheckContainerSlot([]any{proxy}, "fleet", "fleet"); err != nil {
		t.Fatal(err)
	}
	proxy["volumeMounts"] = nil
	if CheckContainerSlot([]any{proxy}, "fleet", "fleet") == nil {
		t.Fatal("accepted proxy without the fleet configuration")
	}
}

func TestDirectRedfishService(t *testing.T) {
	port := map[string]any{"name": "redfish", "protocol": "TCP", "port": float64(443), "targetPort": float64(443)}
	spec := map[string]any{"type": "ClusterIP", "ports": []any{port}}
	if !directRedfishService(spec) {
		t.Fatal("expected the direct Rust BMC service to be eligible for teardown")
	}
	for field, other := range map[string]any{"name": "admin", "protocol": "UDP", "port": float64(80), "targetPort": float64(8443)} {
		original := port[field]
		port[field] = other
		if directRedfishService(spec) {
			t.Errorf("accepted a service with %s=%v", field, other)
		}
		port[field] = original
	}
	spec["ports"] = []any{port, port}
	if directRedfishService(spec) {
		t.Fatal("accepted a multiport service")
	}
}

func TestDirectNVOSService(t *testing.T) {
	ports := DirectNVOSPorts()
	spec := map[string]any{"type": "ClusterIP", "ports": []any{ports[2], ports[0], ports[1]}}
	if !directNVOSService(spec) {
		t.Fatal("rejected owned NVOS ports in API order")
	}
	ports[0]["targetPort"] = 443
	if directNVOSService(spec) {
		t.Fatal("accepted a foreign NVUE target")
	}
	spec["ports"] = []any{ports[1], ports[1], ports[2]}
	if directNVOSService(spec) {
		t.Fatal("accepted duplicate port")
	}
}

type partialSite struct {
	Kubernetes
	objects map[string]map[string]any
}

func (p partialSite) Get(_ context.Context, ns, kind, name string) (map[string]any, error) {
	return p.objects[ns+"/"+kind+"/"+name], nil
}

func (partialSite) Kubectl(_ context.Context, input []byte, args ...string) ([]byte, error) {
	if input != nil || len(args) < 3 || args[2] != "get" {
		panic("unexpected mutation during partial site check")
	}
	return []byte(`{"items":[]}`), nil
}

func TestUnpublishedSiteRequiresVerifiedManagementAndNoAttachments(t *testing.T) {
	target := types.Target{Name: "fleet", Namespace: "core", CoreDeployment: "api", CoreService: "api", SiteID: "bfbdec5e-daa8-4fed-83d3-994fe39d017f", AgentNamespace: "rest", AgentConfigMap: "agent", RMSNamespace: "rms"}
	kube := partialSite{objects: map[string]map[string]any{}}
	client := Client{Kube: kube}
	ctx := context.Background()
	if err := client.DetachForPlacement(ctx, target, true); err != nil {
		t.Fatal(err)
	}
	if err := client.Detach(ctx, target); err == nil {
		t.Fatal("unguarded teardown accepted missing site identity")
	}
	for _, key := range []string{"/namespace/rest", "core/deployment/api", "rest/configmap/agent", "core/configmaps/fleet"} {
		kube.objects[key] = map[string]any{}
		if err := client.DetachForPlacement(ctx, target, true); err == nil {
			t.Fatalf("accepted partial site with %s", key)
		}
		delete(kube.objects, key)
	}
}
