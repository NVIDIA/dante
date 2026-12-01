// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"context"
	"github.com/nvidia/dante/src/dante/pkg/dsx/mirage/types"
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
	spec := map[string]any{"containers": entries("nico-api", name+"-mirage", "external"), "initContainers": entries(name+"-init", "platform-init"), "volumes": entries(name+"-state", "platform-state"), "hostAliases": []any{map[string]any{"ip": "127.0.0.1", "hostnames": []any{"nico-api.nico-system.svc.cluster.local", "other.local"}}}}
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
func TestMirageContainerSlot(t *testing.T) {
	runtime := Container("registry/mirage", nil, nil, nil)
	if runtime["name"] != "mirage" {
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
