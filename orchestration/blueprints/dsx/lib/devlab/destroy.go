// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package devlab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/nvidia/dante/src/dante/pkg/dsx/devlab/types"
)

const ownerKey = "dante.nvidia.com/simulator-fleet"
const proxyKey = "dante.nvidia.com/stratumsim-proxy"
const siteKey = "dante.nvidia.com/site-id"

type Kubernetes interface {
	Get(context.Context, string, string, string) (map[string]any, error)
	Kubectl(context.Context, []byte, ...string) ([]byte, error)
	WaitDeployment(context.Context, string, string) error
}
type Client struct {
	Kube   Kubernetes
	DryRun bool
}

var dnsLabel = regexp.MustCompile("^[a-z0-9]([-a-z0-9]*[a-z0-9])?$")

func validateTarget(t types.Target) error {
	if _, e := uuid.Parse(t.SiteID); e != nil {
		return fmt.Errorf("destroy-devlab requires the paired site UUID")
	}
	names := []string{t.Name, t.Namespace, t.CoreDeployment, t.CoreService, t.RMSNamespace, t.AgentNamespace, t.AgentConfigMap}
	if t.SimulatorName != "" || t.SimulatorNamespace != "" {
		names = append(names, t.SimulatorName, t.SimulatorNamespace)
	}
	for _, v := range names {
		if !dnsLabel.MatchString(v) || len(v) > 63 {
			return fmt.Errorf("missing or invalid Devlab target name %q", v)
		}
	}
	if t.Namespace == t.RMSNamespace || t.Namespace == t.SimulatorNamespace || t.RMSNamespace == t.SimulatorNamespace {
		return fmt.Errorf("expected distinct Core, RMS and StratumSIM namespaces")
	}
	return nil
}

func detachDeployment(dep map[string]any, t types.Target, core bool) (bool, error) {
	meta := obj(dep["metadata"])
	owner := str(obj(meta["labels"])[ownerKey])
	if owner == "" {
		return false, nil
	}
	if owner != t.Name {
		return false, fmt.Errorf("deployment %s belongs to fleet %s", meta["name"], owner)
	}
	template := obj(obj(dep["spec"])["template"])
	spec := obj(template["spec"])
	volumes := []string{t.Name, t.Name + "-no-api"}
	containers := []string{t.Name + "-network"}
	if core {
		if CheckContainerSlot(array(spec["containers"]), owner, t.Name) == nil {
			containers = append(containers, ContainerName)
		}
		volumes = append(volumes, t.Name+"-state", t.Name+"-ca", t.Name+"-scout-config", t.Name+"-node-access", t.Name+"-boot-receipt-auth", t.Name+"-boot-receipt-binding")
		containers = append(containers, t.Name+"-devlab", t.Name+"-scout", t.Name+"-host-scout")
		host := t.CoreService + "." + t.Namespace + ".svc.cluster.local"
		var aliases []any
		for _, a := range array(spec["hostAliases"]) {
			entry := obj(a)
			if entry["ip"] == "127.0.0.1" {
				var keep []any
				for _, h := range array(entry["hostnames"]) {
					if h != host {
						keep = append(keep, h)
					}
				}
				if len(keep) == 0 {
					continue
				}
				entry["hostnames"] = keep
			}
			aliases = append(aliases, a)
		}
		if len(aliases) == 0 {
			delete(spec, "hostAliases")
		} else {
			spec["hostAliases"] = aliases
		}
	}
	spec["volumes"] = WithoutNamed(array(spec["volumes"]), volumes...)
	spec["containers"] = WithoutNamed(array(spec["containers"]), containers...)
	if len(array(spec["containers"])) == 0 {
		return false, fmt.Errorf("detach would remove every container in %v", meta["name"])
	}
	spec["initContainers"] = WithoutNamed(array(spec["initContainers"]), t.Name+"-init")
	tm := obj(template["metadata"])
	delete(obj(tm["annotations"]), "dante.nvidia.com/fleet-runtime")
	for _, key := range []string{ownerKey, proxyKey} {
		if obj(tm["labels"])[key] == t.Name {
			delete(obj(tm["labels"]), key)
		}
	}
	delete(obj(meta["labels"]), ownerKey)
	return true, nil
}

type removable struct{ ns, resource, name, uid, version string }

func (c Client) Detach(ctx context.Context, t types.Target) error {
	return c.DetachForPlacement(ctx, t, false)
}

// DetachForPlacement can recognize an unpublished site in a verified management cluster.
func (c Client) DetachForPlacement(ctx context.Context, t types.Target, verifiedManagement bool) error {
	if err := validateTarget(t); err != nil {
		return err
	}
	if c.DryRun {
		return nil
	}
	agent, err := c.Kube.Get(ctx, t.AgentNamespace, "configmap", t.AgentConfigMap)
	if err != nil {
		return err
	}
	data := obj(agent["data"])
	unpublished := false
	if agent == nil && verifiedManagement {
		namespace, err := c.Kube.Get(ctx, "", "namespace", t.AgentNamespace)
		if err != nil {
			return err
		}
		unpublished = namespace == nil
	}
	if !unpublished && data["CLUSTER_ID"] != t.SiteID {
		return fmt.Errorf("site-agent UUID differs from destroy target")
	}
	if !unpublished && t.AgentNamespace != t.Namespace {
		host := t.CoreService + "." + t.Namespace + ".svc.cluster.local"
		if data["CORE_GRPC_ADDRESS"] != host+":1079" && data["CORE_GRPC_ADDRESS"] != host+".:1079" {
			return fmt.Errorf("site agent points to another Core")
		}
	}
	// Preflight both deployment edits and every deletion before modifying either namespace.
	var edits []map[string]any
	var wait []map[string]any
	for i, where := range [][2]string{{t.Namespace, t.CoreDeployment}, {t.RMSNamespace, "rms-api-server"}} {
		dep, err := c.Kube.Get(ctx, where[0], "deployment", where[1])
		if err != nil {
			return err
		}
		if dep == nil {
			continue
		}
		if unpublished && i == 0 {
			return fmt.Errorf("Core deployment exists without its site agent")
		}
		changed, err := detachDeployment(dep, t, i == 0)
		if err != nil {
			return err
		}
		if changed {
			edits = append(edits, dep)
		}
		wait = append(wait, obj(dep["metadata"]))
	}
	var removals []removable
	add := func(o map[string]any, ns, resource, name string) error {
		if o == nil {
			return nil
		}
		m := obj(o["metadata"])
		labels := obj(m["labels"])
		annotations := obj(m["annotations"])
		if m["namespace"] != ns || m["name"] != name || labels[ownerKey] != t.Name || (annotations[siteKey] != nil && annotations[siteKey] != t.SiteID) {
			return fmt.Errorf("foreign Devlab attachment %s/%s", ns, name)
		}
		uid, rv := str(m["uid"]), str(m["resourceVersion"])
		if uid == "" || rv == "" {
			return fmt.Errorf("missing object identity for %s", name)
		}
		removals = append(removals, removable{ns, resource, name, uid, rv})
		return nil
	}
	raw, err := c.Kube.Kubectl(ctx, nil, "-n", t.Namespace, "get", "services", "-l", ownerKey+"="+t.Name, "-o", "json")
	if err != nil {
		return err
	}
	var list struct{ Items []map[string]any }
	if err = json.Unmarshal(raw, &list); err != nil {
		return err
	}
	for _, svc := range list.Items {
		m := obj(svc["metadata"])
		spec := obj(svc["spec"])
		ips := array(spec["externalIPs"])
		if m["name"] == t.Name+"-device-backend" && len(ips) == 0 && spec["type"] == "ClusterIP" && obj(m["annotations"])[siteKey] == t.SiteID && obj(spec["selector"])[proxyKey] == t.Name {
			if err := add(svc, t.Namespace, "services", t.Name+"-device-backend"); err != nil {
				return err
			}
			continue
		}
		if obj(m["annotations"])[siteKey] != t.SiteID || len(ips) != 1 {
			return fmt.Errorf("unrecognized published Service %v", m["name"])
		}
		ip, err := netip.ParseAddr(str(ips[0]))
		if err != nil || !ip.Is4() {
			return fmt.Errorf("invalid published Service address")
		}
		name := t.Name + "-" + strings.ReplaceAll(ip.String(), ".", "-")
		if len(obj(spec["selector"])) == 0 {
			if !directRedfishService(spec) && !directNVOSService(spec) {
				return fmt.Errorf("unrecognized selectorless Service %s", name)
			}
			slice, err := c.Kube.Get(ctx, t.Namespace, "endpointslices", name)
			if err != nil {
				return err
			}
			if slice != nil {
				labels := obj(obj(slice["metadata"])["labels"])
				if labels["kubernetes.io/service-name"] != name || labels["endpointslice.kubernetes.io/managed-by"] != "devlab.dante.nvidia.com" {
					return fmt.Errorf("foreign direct BMC slice %s", name)
				}
				if err := add(slice, t.Namespace, "endpointslices", name); err != nil {
					return err
				}
			}
		} else if obj(spec["selector"])[proxyKey] != t.Name {
			return fmt.Errorf("unrecognized published Service %s", name)
		}
		if err = add(svc, t.Namespace, "services", name); err != nil {
			return err
		}
	}
	for _, key := range [][3]string{{t.SimulatorNamespace, "services", t.SimulatorName + "-fleet-runtime"}, {t.RMSNamespace, "configmaps", t.Name}, {t.Namespace, "configmaps", t.Name}} {
		if key[0] == "" {
			continue
		}
		o, err := c.Kube.Get(ctx, key[0], key[1], key[2])
		if err != nil {
			return err
		}
		if err = add(o, key[0], key[1], key[2]); err != nil {
			return err
		}
	}
	if unpublished {
		if len(edits) != 0 || len(removals) != 0 {
			return fmt.Errorf("Devlab attachments exist without their site agent")
		}
		return nil
	}
	for _, dep := range edits {
		b, err := json.Marshal(dep)
		if err != nil {
			return err
		}
		if _, err = c.Kube.Kubectl(ctx, b, "replace", "-f", "-"); err != nil {
			return err
		}
	}
	for _, m := range wait {
		if err = c.Kube.WaitDeployment(ctx, str(m["namespace"]), str(m["name"])); err != nil {
			return err
		}
	}
	for _, r := range removals {
		b, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": r.uid, "resourceVersion": r.version}})
		path := "/api/v1/namespaces/" + r.ns + "/" + r.resource + "/" + r.name
		if r.resource == "endpointslices" {
			path = "/apis/discovery.k8s.io/v1/namespaces/" + r.ns + "/" + r.resource + "/" + r.name
		}
		if _, err = c.Kube.Kubectl(ctx, b, "delete", "--raw", path, "-f", "-"); err != nil {
			return err
		}
		if _, err = c.Kube.Kubectl(ctx, nil, "-n", r.ns, "wait", "--for=delete", r.resource+"/"+r.name, "--timeout=120s"); err != nil {
			return err
		}
	}
	return nil
}

func directRedfishService(spec map[string]any) bool {
	ports := array(spec["ports"])
	if spec["type"] != "ClusterIP" || len(ports) != 1 {
		return false
	}
	p := obj(ports[0])
	return p["name"] == "redfish" && p["protocol"] == "TCP" && fmt.Sprint(p["port"]) == "443" && fmt.Sprint(p["targetPort"]) == "443"
}

// DirectNVOSPorts describes the native switch Service and its Incus listeners.
func DirectNVOSPorts() []map[string]any {
	return []map[string]any{
		{"name": "nvue", "port": 443, "targetPort": 8443, "protocol": "TCP"},
		{"name": "ssh", "port": 22, "targetPort": 22, "protocol": "TCP"},
		{"name": "nmxc", "port": 9370, "targetPort": 9370, "protocol": "TCP"},
		{"name": "nmxt", "port": 9352, "targetPort": 9352, "protocol": "TCP"},
	}
}

func directNVOSService(spec map[string]any) bool {
	ports := array(spec["ports"])
	expected := DirectNVOSPorts()
	if len(ports) == 3 {
		// Earlier tray images exposed NVUE, SSH and NMX-C.
		expected = expected[:3]
	}
	if spec["type"] != "ClusterIP" || len(ports) != len(expected) {
		return false
	}
	byName := make(map[string]map[string]any, len(expected))
	for _, port := range expected {
		byName[str(port["name"])] = port
	}
	for _, value := range ports {
		p := obj(value)
		name := str(p["name"])
		want := byName[name]
		if want == nil || p["protocol"] != want["protocol"] || fmt.Sprint(p["port"]) != fmt.Sprint(want["port"]) || fmt.Sprint(p["targetPort"]) != fmt.Sprint(want["targetPort"]) {
			return false
		}
		delete(byName, name)
	}
	return true
}
