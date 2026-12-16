// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
	"net"
	"net/http"
	"sort"
	"strings"
)

type bootReceiptRuntime struct {
	resources []map[string]any
	binding   string
}

// prepareBootReceiptRuntime binds independent hardware and Scout generations
// without changing the admitted Scout configuration or importing producer state.
func (c Client) prepareBootReceiptRuntime(ctx context.Context, r Request, p plan) (bootReceiptRuntime, error) {
	if r.HardwareBootReceiptSecret == "" {
		return bootReceiptRuntime{}, nil
	}
	if c.DryRun {
		return bootReceiptRuntime{}, nil
	}
	secret, err := c.Kube.Get(ctx, p.Simulator.Namespace, "secret", r.HardwareBootReceiptSecret)
	if err != nil {
		return bootReceiptRuntime{}, fmt.Errorf("read hardware boot receipt Secret: %w", err)
	}
	encoded := str(obj(secret["data"])["token"])
	token, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(token) < 32 || len(token) > 512 || strings.IndexFunc(string(token), func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt Secret requires a printable 32 to 512 byte token without whitespace")
	}
	secretMeta := obj(secret["metadata"])
	if secretMeta["namespace"] != p.Simulator.Namespace || secretMeta["name"] != r.HardwareBootReceiptSecret || str(secretMeta["uid"]) == "" {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt Secret identity is missing")
	}
	raw, err := c.Kube.Kubectl(ctx, nil, "get", "pods", "--namespace", p.Simulator.Namespace, "--selector", "dante.nvidia.com/stratumsim="+p.Simulator.Name, "-o", "json")
	if err != nil {
		return bootReceiptRuntime{}, fmt.Errorf("read hardware receipt producer Pod: %w", err)
	}
	var pods map[string]any
	if err = json.Unmarshal(raw, &pods); err != nil {
		return bootReceiptRuntime{}, fmt.Errorf("decode hardware receipt producer Pod list")
	}
	active := []map[string]any{}
	for _, value := range array(pods["items"]) {
		pod := obj(value)
		if obj(pod["metadata"])["deletionTimestamp"] == nil {
			active = append(active, pod)
		}
	}
	if len(active) != 1 {
		return bootReceiptRuntime{}, fmt.Errorf("boot receipt source requires exactly one current hardware Pod")
	}
	pod := active[0]
	m := obj(pod["metadata"])
	labels := obj(m["labels"])
	annotations := obj(m["annotations"])
	if m["namespace"] != p.Simulator.Namespace || str(m["uid"]) == "" || labels["app.kubernetes.io/managed-by"] != "DANTE" || labels["dante.nvidia.com/stratumsim"] != p.Simulator.Name || annotations["dante.nvidia.com/dataset-sha256"] != p.Simulator.DatasetSHA256 {
		return bootReceiptRuntime{}, fmt.Errorf("boot receipt producer Pod ownership or dataset does not match")
	}
	ready := false
	for _, value := range array(obj(pod["status"])["conditions"]) {
		condition := obj(value)
		ready = ready || condition["type"] == "Ready" && condition["status"] == "True"
	}
	if !ready || obj(pod["status"])["phase"] != "Running" {
		return bootReceiptRuntime{}, fmt.Errorf("boot receipt producer Pod is not Ready")
	}
	if err := verifyBootReceiptProducer(pod, r.HardwareBootReceiptSecret); err != nil {
		return bootReceiptRuntime{}, err
	}
	inventory, err := c.request(ctx, http.MethodGet, strings.TrimRight(p.Simulator.APIURL, "/")+"/api/v1/datacenter/inventory", nil)
	if err != nil {
		return bootReceiptRuntime{}, err
	}
	data := obj(inventory["data"])
	observed := obj(data["inventory"])
	generation, ok := observed["deployment_generation"].(float64)
	revision := str(observed["static_revision"])
	if data["loaded"] != true || !ok || generation < 1 || generation > 9007199254740991 || generation != float64(uint64(generation)) || !strings.HasPrefix(revision, "sha256:") || len(revision) != 71 {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt source has no accepted inventory identity")
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(revision, "sha256:")); err != nil {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt revision is not a SHA256 identity")
	}
	currentPod, err := c.Kube.Get(ctx, p.Simulator.Namespace, "pod", str(m["name"]))
	if err != nil || obj(currentPod["metadata"])["uid"] != m["uid"] || obj(currentPod["metadata"])["deletionTimestamp"] != nil {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt source changed during inventory observation")
	}
	hosts := []map[string]any{}
	for _, device := range p.Devices {
		if !isCompute(device.Kind) {
			continue
		}
		mac, err := net.ParseMAC(device.HostMAC)
		if err != nil || len(mac) != 6 {
			return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt binding requires a host PF MAC")
		}
		attached := 0
		for _, candidate := range p.Devices {
			if candidate.Kind == "bluefield-dpu" && candidate.Parent == device.Label {
				attached++
			}
		}
		if attached != 1 {
			return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt binding requires one selected attached DPU per host")
		}
		hosts = append(hosts, map[string]any{"scout_equipment": device.Label, "hardware_equipment": device.Label, "host_pf_mac": strings.ToLower(mac.String())})
	}
	if len(hosts) == 0 {
		return bootReceiptRuntime{}, fmt.Errorf("hardware boot receipt binding contains no hosts")
	}
	sort.Slice(hosts, func(i, j int) bool { return str(hosts[i]["scout_equipment"]) < str(hosts[j]["scout_equipment"]) })
	binding, err := json.Marshal(map[string]any{"source_url": "http://" + p.Simulator.Name + "-fleet-runtime." + p.Simulator.Namespace + ".svc.cluster.local:8088", "source_id": m["uid"], "static_revision": revision, "deployment_generation": uint64(generation), "hosts": hosts})
	if err != nil {
		return bootReceiptRuntime{}, err
	}
	name := r.Name + "-boot-receipts"
	copyMeta := meta(r, name, r.Namespace)
	copyMeta["annotations"] = map[string]any{"dante.nvidia.com/receipt-source-secret-uid": secretMeta["uid"], "dante.nvidia.com/receipt-source-secret-version": secretMeta["resourceVersion"]}
	resources := []map[string]any{
		{"apiVersion": "v1", "kind": "Secret", "metadata": copyMeta, "type": "Opaque", "data": map[string]any{"token": encoded}},
		{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, name, r.Namespace), "data": map[string]any{"binding.json": string(binding)}},
	}
	for _, resource := range resources {
		existing, err := c.Kube.Get(ctx, r.Namespace, strings.ToLower(str(resource["kind"])), name)
		if err != nil {
			return bootReceiptRuntime{}, err
		}
		if err = own(existing, r); err != nil {
			return bootReceiptRuntime{}, err
		}
	}
	return bootReceiptRuntime{resources: resources, binding: string(binding)}, nil
}

func verifyBootReceiptProducer(pod map[string]any, secret string) error {
	spec := obj(pod["spec"])
	volumeNames := map[string]bool{}
	for _, value := range array(spec["volumes"]) {
		volume := obj(value)
		if obj(volume["secret"])["secretName"] == secret {
			for _, item := range array(obj(volume["secret"])["items"]) {
				if obj(item)["key"] == "token" && obj(item)["path"] == "token" {
					volumeNames[str(volume["name"])] = true
				}
			}
		}
	}
	for _, value := range array(spec["containers"]) {
		container := obj(value)
		if container["name"] != "stratumsim" {
			continue
		}
		env := map[string]map[string]any{}
		for _, value := range array(container["env"]) {
			entry := obj(value)
			env[str(entry["name"])] = entry
		}
		binary := ""
		switch command := container["command"].(type) {
		case []any:
			if len(command) > 0 {
				binary = str(command[0])
			}
		case []string:
			if len(command) > 0 {
				binary = command[0]
			}
		}
		if err := simruntime.Validate(binary); err != nil {
			return err
		}
		prefix := simruntime.Env(binary, "")
		{
			file := str(env[prefix+"BOOT_RECEIPT_TOKEN_FILE"]["value"])
			identity := obj(obj(env[prefix+"BOOT_RECEIPT_SOURCE_ID"]["valueFrom"])["fieldRef"])
			for _, value := range array(container["volumeMounts"]) {
				mount := obj(value)
				if volumeNames[str(mount["name"])] && mount["readOnly"] == true && file == str(mount["mountPath"])+"/token" && identity["fieldPath"] == "metadata.uid" {
					return nil
				}
			}
		}
	}
	return fmt.Errorf("hardware boot receipt producer must use the selected token file and Pod UID identity")
}
