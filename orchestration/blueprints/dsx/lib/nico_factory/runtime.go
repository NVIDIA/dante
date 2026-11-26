// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"regexp"
	"strings"
)

//go:embed assets/network_bridge.py
var bridge string

const ownerKey = "dante.nvidia.com/simulator-fleet"
const fingerprintKey = "dante.nvidia.com/fleet-fingerprint"

func meta(r Request, name, ns string) map[string]any {
	return map[string]any{"name": name, "namespace": ns, "labels": map[string]any{ownerKey: r.Name}}
}
func own(o map[string]any, r Request) error {
	if o != nil && obj(obj(o["metadata"])["labels"])[ownerKey] != r.Name {
		return fmt.Errorf("refusing to adopt existing unowned %s/%s", o["kind"], obj(o["metadata"])["name"])
	}
	return nil
}
func (c Client) applyOwned(ctx context.Context, r Request, o map[string]any) error {
	m := obj(o["metadata"])
	prior, e := c.Kube.Get(ctx, str(m["namespace"]), str(o["kind"]), str(m["name"]))
	if e != nil {
		return e
	}
	if e = own(prior, r); e != nil {
		return e
	}
	return c.Kube.Apply(ctx, o)
}
func (c Client) preflight(ctx context.Context, r Request, p plan) (map[string]any, map[string]any, error) {
	agent, e := c.Kube.Get(ctx, r.Namespace, "configmap", r.SiteAgentConfigMap)
	if e != nil {
		return nil, nil, e
	}
	if obj(agent["data"])["CLUSTER_ID"] != r.SiteID {
		return nil, nil, fmt.Errorf("site-agent identity does not match simulator site_id")
	}
	deployment, e := c.Kube.Get(ctx, r.Namespace, "deployment", r.CoreDeployment)
	if e != nil {
		return nil, nil, e
	}
	if deployment == nil {
		return nil, nil, fmt.Errorf("dedicated Core Deployment is missing")
	}
	if n := obj(deployment["spec"])["replicas"]; n != nil && n != float64(1) && n != 1 {
		return nil, nil, fmt.Errorf("simulated source ownership requires exactly one Core replica")
	}
	spec := obj(obj(obj(deployment["spec"])["template"])["spec"])
	if spec["hostNetwork"] == true || spec["hostPID"] == true {
		return nil, nil, fmt.Errorf("simulator routes require an isolated Pod network")
	}
	prior := str(obj(obj(deployment["metadata"])["labels"])[ownerKey])
	if prior != "" && prior != r.Name {
		return nil, nil, fmt.Errorf("the Core belongs to another simulator fleet")
	}
	containers := array(spec["containers"])
	if prior == "" && (len(containers) != 1 || len(array(spec["hostAliases"])) != 0) {
		return nil, nil, fmt.Errorf("the Core has preexisting sidecars or host aliases; refusing to overwrite")
	}
	state, e := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name)
	if e != nil {
		return nil, nil, e
	}
	if e = own(state, r); e != nil {
		return nil, nil, e
	}
	if state != nil && obj(obj(state["metadata"])["annotations"])[fingerprintKey] != p.Fingerprint {
		return nil, nil, fmt.Errorf("fleet identity changed; use a separate deployment rather than replacing an enrolled fleet")
	}
	secret, e := c.Kube.Get(ctx, r.Namespace, "secret", r.CoreCASecret)
	if e != nil {
		return nil, nil, e
	}
	if str(obj(secret["data"])["ca.crt"]) == "" {
		return nil, nil, fmt.Errorf("the Core CA Secret must contain ca.crt")
	}
	config, e := c.Kube.Get(ctx, r.Namespace, "configmap", r.CoreConfigMap)
	if e != nil {
		return nil, nil, e
	}
	if config == nil {
		return nil, nil, fmt.Errorf("the Core site ConfigMap is missing")
	}
	copyData, _ := json.Marshal(config)
	var copyConfig map[string]any
	_ = json.Unmarshal(copyData, &copyConfig)
	if e = enableExplorer(copyConfig); e != nil {
		return nil, nil, e
	}
	// Reject prefixes that would capture existing cluster traffic inside the Pod.
	b, _ := netip.ParsePrefix(r.BMCNetwork)
	h, _ := netip.ParsePrefix(r.HostNetwork)
	for _, kind := range []string{"services", "pods"} {
		raw, e := c.Kube.Kubectl(ctx, nil, "get", kind, "--all-namespaces", "-o", "json")
		if e != nil {
			return nil, nil, e
		}
		var list map[string]any
		if json.Unmarshal(raw, &list) != nil {
			return nil, nil, fmt.Errorf("invalid cluster address inventory")
		}
		for _, v := range array(list["items"]) {
			o := obj(v)
			address := str(obj(o["spec"])["clusterIP"])
			if kind == "pods" {
				address = str(obj(o["status"])["podIP"])
			}
			if ip, e := netip.ParseAddr(address); e == nil && (b.Contains(ip) || h.Contains(ip)) {
				return nil, nil, fmt.Errorf("simulator prefixes overlap a real cluster address")
			}
		}
	}
	return deployment, config, nil
}
func enableExplorer(config map[string]any) error {
	re := regexp.MustCompile(`(?ms)^\[site_explorer\]\s*\n.*?(?:\z|\n\[)`)
	data := obj(config["data"])
	sections := map[string][]int{}
	for key, value := range data {
		if strings.HasSuffix(key, ".toml") {
			locations := re.FindAllStringIndex(str(value), -1)
			if len(locations) > 1 {
				return fmt.Errorf("expected exactly one site_explorer TOML section")
			}
			if len(locations) == 1 {
				sections[key] = locations[0]
			}
		}
	}
	// Core charts publish both names while consumers migrate from carbide to nico.
	// Only accept these aliases when the complete configuration is identical.
	aliases := len(sections) == 2 && sections["carbide-api-site-config.toml"] != nil && sections["nico-api-site-config.toml"] != nil && data["carbide-api-site-config.toml"] == data["nico-api-site-config.toml"]
	if len(sections) != 1 && !aliases {
		return fmt.Errorf("expected exactly one site_explorer TOML section or identical Core configuration aliases")
	}
	for key, loc := range sections {
		text := str(data[key])
		end := loc[1]
		if strings.HasSuffix(text[loc[0]:end], "\n[") {
			end -= 2
		}
		section := text[loc[0]:end]
		for _, setting := range []string{"create_machines = true", "create_switches = true", "create_power_shelves = true", "run_interval = \"30s\"", "explorations_per_run = 500", "concurrent_explorations = 64", "machines_created_per_run = 100", "switches_created_per_run = 50", "power_shelves_created_per_run = 50"} {
			k := strings.Split(setting, " ")[0]
			line := regexp.MustCompile(`(?m)^` + k + `\s*=.*$`)
			if line.MatchString(section) {
				section = line.ReplaceAllString(section, setting)
			} else {
				section = strings.TrimRight(section, "\n") + "\n" + setting + "\n"
			}
		}
		data[key] = text[:loc[0]] + section + text[end:]
	}
	return nil
}
func (c Client) install(ctx context.Context, r Request, p plan, dep, config map[string]any) error {
	host := p.Simulator.Name + "-fleet-runtime." + p.Simulator.Namespace + ".svc.cluster.local"
	routes := map[string]any{}
	for _, d := range p.Devices {
		routes[d.IP] = map[string]any{"host": host, "port": d.Port}
	}
	data, _ := json.Marshal(map[string]any{"routes": routes})
	cm := map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name, r.Namespace), "data": map[string]any{"routes.json": string(data), "network_bridge.py": bridge}}
	obj(cm["metadata"])["annotations"] = map[string]any{fingerprintKey: p.Fingerprint}
	service := map[string]any{"apiVersion": "v1", "kind": "Service", "metadata": meta(r, p.Simulator.Name+"-fleet-runtime", p.Simulator.Namespace), "spec": map[string]any{"clusterIP": "None", "selector": map[string]any{"dante.nvidia.com/stratumsim": p.Simulator.Name}, "ports": []any{map[string]any{"name": "api", "port": 8088, "targetPort": 8088}}}}
	pvcSpec := map[string]any{"accessModes": []any{"ReadWriteOnce"}, "resources": map[string]any{"requests": map[string]any{"storage": "1Gi"}}}
	if r.StorageClass != "" {
		pvcSpec["storageClassName"] = r.StorageClass
	}
	pvc := map[string]any{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": meta(r, r.Name, r.Namespace), "spec": pvcSpec}
	for _, o := range []map[string]any{service, pvc, cm} {
		if e := c.applyOwned(ctx, r, o); e != nil {
			return e
		}
	}
	original, _ := json.Marshal(dep)
	oldConfig, _ := json.Marshal(config)
	if e := enableExplorer(config); e != nil {
		return e
	}
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	security := map[string]any{"runAsUser": 65532, "runAsGroup": 65532, "runAsNonRoot": true, "allowPrivilegeEscalation": false, "capabilities": map[string]any{"drop": []any{"ALL"}}}
	mount := func(name, path string) map[string]any {
		return map[string]any{"name": name, "mountPath": path, "readOnly": true}
	}
	noAPI := mount(r.Name+"-no-api", "/var/run/secrets/kubernetes.io/serviceaccount")
	stateMount := map[string]any{"name": r.Name + "-state", "mountPath": "/state"}
	init := map[string]any{"name": r.Name + "-init", "image": r.NetworkImage, "command": []any{"sh", "-ec", "ip route replace local " + r.BMCNetwork + " dev lo\nip route replace local " + r.HostNetwork + " dev lo\npython3 -c \"import os; os.chown('/state',65532,65532); os.chmod('/state',0o700)\""}, "securityContext": map[string]any{"runAsUser": 0, "capabilities": map[string]any{"add": []any{"NET_ADMIN"}}}, "volumeMounts": []any{stateMount, noAPI}}
	resource := func(mem string) map[string]any {
		return map[string]any{"requests": map[string]any{"cpu": "100m", "memory": "128Mi"}, "limits": map[string]any{"cpu": "4", "memory": mem}}
	}
	network := map[string]any{"name": r.Name + "-network", "image": r.NetworkImage, "command": []any{"python3", "/fleet/network_bridge.py", "/fleet/routes.json"}, "securityContext": security, "volumeMounts": []any{mount(r.Name, "/fleet"), noAPI}, "resources": resource("512Mi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/healthz", "port": 8089}, "periodSeconds": 5}}
	scout := map[string]any{"name": r.Name + "-scout", "image": r.ScoutImage, "command": []any{"/stratumsim"}, "args": []any{"--db-mode", "file", "--db-path", "/state/settings.db"}, "env": []any{map[string]any{"name": "STRATUMSIM_WORKER_THREADS", "value": "4"}}, "securityContext": security, "volumeMounts": []any{stateMount, mount(r.Name+"-ca", "/trust"), noAPI}, "resources": resource("4Gi"), "readinessProbe": map[string]any{"httpGet": map[string]any{"path": "/api/v1/health", "port": 8088}, "periodSeconds": 5}}
	replaceNamed := func(field string, values ...map[string]any) {
		items := array(spec[field])
		for _, v := range values {
			matched := false
			for i, item := range items {
				if obj(item)["name"] == v["name"] {
					items[i] = v
					matched = true
					break
				}
			}
			if !matched {
				items = append(items, v)
			}
		}
		spec[field] = items
	}
	replaceNamed("containers", network, scout)
	replaceNamed("initContainers", init)
	replaceNamed("volumes", map[string]any{"name": r.Name, "configMap": map[string]any{"name": r.Name}}, map[string]any{"name": r.Name + "-state", "persistentVolumeClaim": map[string]any{"claimName": r.Name}}, map[string]any{"name": r.Name + "-no-api", "emptyDir": map[string]any{}}, map[string]any{"name": r.Name + "-ca", "secret": map[string]any{"secretName": r.CoreCASecret, "items": []any{map[string]any{"key": "ca.crt", "path": "core-ca.pem"}}}})
	sec := obj(spec["securityContext"])
	sysctls := array(sec["sysctls"])
	have := false
	for _, v := range sysctls {
		if obj(v)["name"] == "net.ipv4.ip_unprivileged_port_start" {
			obj(v)["value"] = "0"
			have = true
		}
	}
	if !have {
		sysctls = append(sysctls, map[string]any{"name": "net.ipv4.ip_unprivileged_port_start", "value": "0"})
	}
	sec["sysctls"] = sysctls
	spec["securityContext"] = sec
	spec["hostAliases"] = []any{map[string]any{"ip": "127.0.0.1", "hostnames": []any{r.CoreService + "." + r.Namespace + ".svc.cluster.local"}}}
	template := obj(obj(dep["spec"])["template"])
	tm := obj(template["metadata"])
	tl := obj(tm["labels"])
	tl[ownerKey] = r.Name
	tm["labels"] = tl
	ta := obj(tm["annotations"])
	ta["dante.nvidia.com/fleet-runtime"] = fmt.Sprintf("%x", sha256.Sum256([]byte(bridge+string(data)+r.ScoutImage+r.NetworkImage)))
	tm["annotations"] = ta
	template["metadata"] = tm
	labels := obj(obj(dep["metadata"])["labels"])
	labels[ownerKey] = r.Name
	obj(dep["metadata"])["labels"] = labels
	// Replace includes resourceVersion: concurrent edits fail instead of being lost.
	for _, pair := range []struct {
		object map[string]any
		before []byte
	}{{config, oldConfig}, {dep, original}} {
		after, _ := json.Marshal(pair.object)
		if reflect.DeepEqual(pair.before, after) {
			continue
		}
		if _, e := c.Kube.Kubectl(ctx, after, "replace", "-f", "-"); e != nil {
			return e
		}
	}
	return c.Kube.WaitDeployment(ctx, r.Namespace, r.CoreDeployment)
}
