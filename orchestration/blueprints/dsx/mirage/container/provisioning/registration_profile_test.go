// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

func profileObject(kind, name, uid, ownerKind, owner string, spec map[string]any) map[string]any {
	meta := map[string]any{"name": name, "uid": uid, "namespace": registrationNamespace, "resourceVersion": "17"}
	if owner != "" {
		meta["ownerReferences"] = []any{map[string]any{"controller": true, "kind": ownerKind, "uid": owner}}
	}
	return map[string]any{"kind": kind, "metadata": meta, "spec": spec}
}

type registrationCluster struct {
	*fakeCluster
	objects []any
	target  string
	patch   map[string]any
}

func (c *registrationCluster) Kubectl(_ context.Context, in []byte, args ...string) ([]byte, error) {
	if args[0] == "get" {
		return json.Marshal(map[string]any{"items": c.objects})
	}
	c.target = args[2]
	return nil, json.Unmarshal(in, &c.patch)
}

func TestRegistrationProfileTargetsOwningGB200Deployment(t *testing.T) {
	deployment := func(name, label string) map[string]any {
		return profileObject("DPUDeployment", name, name, "", "", map[string]any{"dpus": map[string]any{"dpuSets": []any{map[string]any{"dpuNodeSelector": map[string]any{"matchLabels": map[string]any{label: "true"}}}}}})
	}
	generic := deployment("nico-deployment-v2", "carbide.nvidia.com/controlled.node.v2")
	gb := deployment("nico-deployment-v2-g", "carbide.nvidia.com/controlled.node.v2-gb200")
	dpu := func(serial string) map[string]any {
		return profileObject("DPU", serial, "uid-"+serial, "DPUSet", "gb-set", map[string]any{"serialNumber": serial})
	}
	items := []any{generic, gb, profileObject("DPUSet", "generic", "generic-set", "DPUDeployment", "nico-deployment-v2", nil), profileObject("DPUSet", "gb", "gb-set", "DPUDeployment", "nico-deployment-v2-g", nil), dpu("a"), dpu("b")}
	k := &registrationCluster{fakeCluster: newCluster(), objects: items}
	c := Client{Kube: k}
	r := Request{DPFServiceProfile: spark2Registration, RedfishProviders: map[string]string{"dpu-bmc": "rust"}}
	p := plan{Devices: []device{{Kind: "bluefield-dpu", Serial: "a", Parent: "host-1"}, {Kind: "bluefield-dpu", Serial: "b", Parent: "host-2"}}}
	if err := c.applyDPFServiceProfile(context.Background(), r, p); err != nil {
		t.Fatal(err)
	}
	meta := obj(k.patch["metadata"])
	if k.target != "nico-deployment-v2-g" || meta["resourceVersion"] != "17" || meta["uid"] != "nico-deployment-v2-g" || obj(k.patch["spec"])["dpus"] != nil {
		t.Fatalf("unexpected patch %q: %v", k.target, k.patch)
	}
	desired := obj(obj(obj(k.patch["spec"])["services"])["carbide-dpu-agent"])["serviceConfiguration"]
	if desired != "mirage-registration-agent-bf3gb200" || k.fakeCluster.objects[objectKey(registrationNamespace, "DPUServiceConfiguration", desired.(string))] == nil {
		t.Fatal("missing profile agent configuration")
	}
	fleet := map[string]bool{"a": true, "b": true}
	if got, err := registrationDeployment(items[:5], fleet); err != nil || got != nil {
		t.Fatal("must wait for both owned DPUs", got, err)
	}
	if _, err := registrationDeployment(append(slices.Clone(items), dpu("foreign")), fleet); err == nil {
		t.Fatal("selected a deployment with an unrelated DPU")
	}
	if _, err := registrationDeployment(append([]any{deployment("nico-deployment-v2-g", "wrong-selector")}, items[2:]...), fleet); err == nil {
		t.Fatal("selected a non-GB200 deployment")
	}
}
func TestDefaultProfileDoesNotAccessCluster(t *testing.T) {
	if err := (Client{}).applyDPFServiceProfile(context.Background(), Request{}, plan{}); err != nil {
		t.Fatal(err)
	}
}
