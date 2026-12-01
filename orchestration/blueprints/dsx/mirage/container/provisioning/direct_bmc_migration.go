// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/json"
	"fmt"
)

// Kubernetes stops reconciling selector-generated endpoints when a Service
// becomes selectorless. Retire only the old fleet-owned records, after the
// direct slice has been published. A mirrored slice is owned by Endpoints.
func (c Client) retireProxyEndpoints(ctx context.Context, r Request, name string) error {
	svc, err := c.Kube.Get(ctx, r.Namespace, "service", name)
	if err != nil {
		return err
	}
	if svc == nil || own(svc, r) != nil || len(obj(obj(svc["spec"])["selector"])) != 0 {
		return fmt.Errorf("expected a selectorless fleet BMC Service %s", name)
	}
	ep, err := c.Kube.Get(ctx, r.Namespace, "endpoints", name)
	if err != nil {
		return err
	}
	svcUID := str(obj(svc["metadata"])["uid"])
	epUID := str(obj(ep["metadata"])["uid"])
	raw, err := c.Kube.Kubectl(ctx, nil, "get", "endpointslices", "-n", r.Namespace, "-l", "kubernetes.io/service-name="+name, "-o", "json")
	if err != nil {
		return err
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return err
	}
	var stale []map[string]any
	direct := false
	for _, s := range list.Items {
		m := obj(s["metadata"])
		manager := str(obj(m["labels"])["endpointslice.kubernetes.io/managed-by"])
		if manager == "mirage.dante.nvidia.com" && m["name"] == name && own(s, r) == nil {
			direct = true
			continue
		}
		owners := array(m["ownerReferences"])
		if own(s, r) != nil || len(owners) != 1 {
			return fmt.Errorf("unexpected EndpointSlice for BMC Service %s", name)
		}
		o := obj(owners[0])
		serviceOwned := manager == "endpointslice-controller.k8s.io" && o["kind"] == "Service" && svcUID != "" && o["uid"] == svcUID
		endpointsOwned := manager == "endpointslicemirroring-controller.k8s.io" && o["kind"] == "Endpoints" && epUID != "" && o["uid"] == epUID
		if o["controller"] != true || o["name"] != name || (!serviceOwned && !endpointsOwned) {
			return fmt.Errorf("unexpected EndpointSlice owner for BMC Service %s", name)
		}
		if serviceOwned {
			stale = append(stale, s)
		}
	}
	remove := func(path string, item map[string]any) error {
		m := obj(item["metadata"])
		if str(m["uid"]) == "" || str(m["resourceVersion"]) == "" || own(item, r) != nil {
			return fmt.Errorf("cannot verify obsolete BMC endpoint ownership for %s", name)
		}
		body, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]any{"uid": m["uid"], "resourceVersion": m["resourceVersion"]}})
		_, err := c.Kube.Kubectl(ctx, body, "delete", "--raw", path+str(m["name"]), "-f", "-")
		return err
	}
	if ep != nil {
		for _, subset := range array(ep["subsets"]) {
			for _, key := range []string{"addresses", "notReadyAddresses"} {
				for _, addr := range array(obj(subset)[key]) {
					ref := obj(obj(addr)["targetRef"])
					if ref["kind"] != "Pod" || ref["namespace"] != r.Namespace {
						return fmt.Errorf("unexpected legacy Endpoints target for %s", name)
					}
				}
			}
		}
	}
	if !direct || (ep != nil && own(ep, r) != nil) {
		return fmt.Errorf("cannot verify BMC endpoint migration for %s", name)
	}
	for _, s := range stale {
		if err := remove("/apis/discovery.k8s.io/v1/namespaces/"+r.Namespace+"/endpointslices/", s); err != nil {
			return err
		}
	}
	if ep != nil {
		return remove("/api/v1/namespaces/"+r.Namespace+"/endpoints/", ep)
	}
	return nil
}
