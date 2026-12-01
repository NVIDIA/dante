// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
)

// RMS sends BMC requests from its own Pod, so it needs the same address mapping
// as Core. Never install routes in the host or reuse the VM site's RMS.
func (c Client) preflightRMS(ctx context.Context, r Request, p plan) (map[string]any, error) {
	marker, err := c.Kube.Get(ctx, r.RMSNamespace, "configmap", "dante-rms-"+r.RMSRelease)
	if err != nil {
		return nil, err
	}
	labels, data := obj(obj(marker["metadata"])["labels"]), obj(marker["data"])
	if labels["app.kubernetes.io/managed-by"] != "DANTE" || labels["dante.nvidia.com/component"] != "rms" || data["namespace"] != r.RMSNamespace || data["release"] != r.RMSRelease {
		return nil, fmt.Errorf("RMS must be a dedicated deploy-rms release with a matching ownership marker")
	}
	dep, err := c.Kube.Get(ctx, r.RMSNamespace, "deployment", "rms-api-server")
	if err != nil {
		return nil, err
	}
	annotations := obj(obj(dep["metadata"])["annotations"])
	if annotations["meta.helm.sh/release-name"] != r.RMSRelease || annotations["meta.helm.sh/release-namespace"] != r.RMSNamespace {
		return nil, fmt.Errorf("RMS Deployment does not belong to the configured Helm release")
	}
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	if spec["hostNetwork"] == true || spec["hostPID"] == true {
		return nil, fmt.Errorf("RMS bridge requires an isolated Pod network")
	}
	owner := str(obj(obj(dep["metadata"])["labels"])[ownerKey])
	if owner != "" && owner != r.Name {
		return nil, fmt.Errorf("RMS belongs to another fleet")
	}
	if owner == "" {
		for _, field := range []string{"containers", "initContainers", "volumes"} {
			for _, item := range array(spec[field]) {
				name := str(obj(item)["name"])
				if name == r.Name || name == r.Name+"-network" || name == r.Name+"-init" || name == r.Name+"-no-api" {
					return nil, fmt.Errorf("RMS has an unowned resource using the fleet name")
				}
			}
		}
	}
	cm, err := c.Kube.Get(ctx, r.RMSNamespace, "configmap", r.Name)
	if err != nil {
		return nil, err
	}
	if err = own(cm, r); err != nil {
		return nil, err
	}
	if cm != nil && obj(obj(cm["metadata"])["annotations"])[fingerprintKey] != p.Fingerprint {
		return nil, fmt.Errorf("RMS fleet identity changed")
	}
	return dep, nil
}

func (c Client) installRMS(ctx context.Context, r Request, p plan, dep map[string]any) error {
	if r.SharedSiteAgentNamespace != "" {
		// Shared Services reach the Core sidecar from RMS and DPF. On an
		// upgrade remove only the redundant containers installed by this fleet.
		if obj(obj(dep["metadata"])["labels"])[ownerKey] != r.Name {
			return c.Kube.WaitDeployment(ctx, r.RMSNamespace, "rms-api-server")
		}
		spec := obj(obj(obj(dep["spec"])["template"])["spec"])
		changed := false
		for field, owned := range map[string]map[string]bool{
			"containers": {r.Name + "-network": true}, "initContainers": {r.Name + "-init": true},
			"volumes": {r.Name: true, r.Name + "-no-api": true},
		} {
			var retained []any
			items := array(spec[field])
			for _, item := range items {
				if !owned[str(obj(item)["name"])] {
					retained = append(retained, item)
				}
			}
			if len(retained) != len(items) {
				spec[field] = retained
				changed = true
			}
		}
		if changed {
			after, err := json.Marshal(dep)
			if err != nil {
				return err
			}
			if _, err := c.Kube.Kubectl(ctx, after, "replace", "-f", "-"); err != nil {
				return err
			}
		}
		return c.Kube.WaitDeployment(ctx, r.RMSNamespace, "rms-api-server")
	}
	data, _ := json.Marshal(configuredFleetRoutes(r, p))
	metadata := meta(r, r.Name, r.RMSNamespace)
	metadata["annotations"] = map[string]any{fingerprintKey: p.Fingerprint, "dante.nvidia.com/site-id": r.SiteID}
	if err := c.applyOwned(ctx, r, map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": metadata, "data": map[string]any{"routes.json": string(data), "network_bridge.py": bridge}}); err != nil {
		return err
	}
	before, _ := json.Marshal(dep)
	template := obj(obj(dep["spec"])["template"])
	spec := obj(template["spec"])
	mask := map[string]any{"name": r.Name + "-no-api", "mountPath": "/var/run/secrets/kubernetes.io/serviceaccount", "readOnly": true}
	init := map[string]any{"name": r.Name + "-init", "image": r.NetworkImage, "command": []any{"sh", "-ec", fleetLocalRoutes(r, p, false)}, "securityContext": map[string]any{"runAsUser": 0, "capabilities": map[string]any{"add": []any{"NET_ADMIN"}}}, "volumeMounts": []any{mask}}
	container := map[string]any{"name": r.Name + "-network", "image": r.NetworkImage, "command": []any{"python3", "/fleet/network_bridge.py", "/fleet/routes.json"}, "securityContext": map[string]any{"runAsUser": 65532, "runAsGroup": 65532, "runAsNonRoot": true, "allowPrivilegeEscalation": false, "capabilities": map[string]any{"drop": []any{"ALL"}}}, "volumeMounts": []any{map[string]any{"name": r.Name, "mountPath": "/fleet", "readOnly": true}, mask}, "resources": map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "128Mi"}, "limits": map[string]any{"cpu": "4", "memory": "512Mi"}}, "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8089}, "periodSeconds": 5}}
	if r.GoScoutImage != "" {
		// RMS must see the same simulator-facing protocol adaptations as Core.
		// The legacy bridge and image remain unchanged when Go support is omitted.
		container["image"] = compatibilityProxyImage(r)
		container["command"] = []any{"/usr/local/bin/dsx-scout"}
		container["args"] = []any{"proxy", "--config", "/fleet/routes.json"}
	}
	for field, values := range map[string][]map[string]any{"containers": {container}, "initContainers": {init}, "volumes": {{"name": r.Name, "configMap": map[string]any{"name": r.Name}}, {"name": r.Name + "-no-api", "emptyDir": map[string]any{}}}} {
		items := array(spec[field])
		for _, v := range values {
			found := false
			for i, item := range items {
				if obj(item)["name"] == v["name"] {
					items[i] = v
					found = true
					break
				}
			}
			if !found {
				items = append(items, v)
			}
		}
		spec[field] = items
	}
	security := obj(spec["securityContext"])
	sysctls := array(security["sysctls"])
	found := false
	for _, item := range sysctls {
		if obj(item)["name"] == "net.ipv4.ip_unprivileged_port_start" {
			obj(item)["value"] = "0"
			found = true
		}
	}
	if !found {
		sysctls = append(sysctls, map[string]any{"name": "net.ipv4.ip_unprivileged_port_start", "value": "0"})
	}
	security["sysctls"] = sysctls
	spec["securityContext"] = security
	tm := obj(template["metadata"])
	annotations := obj(tm["annotations"])
	runtimeIdentity := bridge + string(data) + r.NetworkImage
	if r.GoScoutImage != "" {
		runtimeIdentity += "|go-proxy=" + compatibilityProxyImage(r)
	}
	annotations["dante.nvidia.com/fleet-runtime"] = fmt.Sprintf("%x", sha256.Sum256([]byte(runtimeIdentity)))
	tm["annotations"] = annotations
	template["metadata"] = tm
	labels := obj(obj(dep["metadata"])["labels"])
	labels[ownerKey] = r.Name
	obj(dep["metadata"])["labels"] = labels
	after, _ := json.Marshal(dep)
	if !bytes.Equal(before, after) {
		if _, err := c.Kube.Kubectl(ctx, after, "replace", "-f", "-"); err != nil {
			return err
		}
	}
	return c.Kube.WaitDeployment(ctx, r.RMSNamespace, "rms-api-server")
}
