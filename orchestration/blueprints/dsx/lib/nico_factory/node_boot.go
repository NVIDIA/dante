// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// The installer writes the image ConfigMap before the Secret, after stock DPF has
// created devices. On a cold site enrollment has to create those devices first.
func (c Client) nodeAccessAvailable(ctx context.Context, r Request, deployment map[string]any) (bool, error) {
	if r.SimulatedNodeAccessSecret == "" {
		return true, nil
	}
	secret, err := c.Kube.Get(ctx, r.Namespace, "secret", r.SimulatedNodeAccessSecret)
	if err == nil && secret == nil && deployment != nil {
		spec := obj(obj(obj(deployment["spec"])["template"])["spec"])
		for _, volume := range array(spec["volumes"]) {
			if obj(volume)["name"] == r.Name+"-node-access" {
				return false, fmt.Errorf("existing runtime is missing its node access Secret %s", r.SimulatedNodeAccessSecret)
			}
		}
		// Reserve the projected Secret name for the installer before starting
		// enrollment. Create cannot replace credentials published concurrently.
		meta := map[string]any{"namespace": r.Namespace, "name": r.SimulatedNodeAccessSecret,
			"labels": map[string]string{"dsx.nvidia.com/simulated-fleet": r.Name}}
		body, _ := json.Marshal(map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": meta, "type": "Opaque",
			"data": map[string]string{"config.json": "", "tenant.crt": "", "tenant.token": ""}})
		_, createErr := c.Kube.Kubectl(ctx, body, "create", "-f", "-", "-o", "name")
		secret, err = c.Kube.Get(ctx, r.Namespace, "secret", r.SimulatedNodeAccessSecret)
		if err == nil && secret == nil {
			if createErr != nil {
				return false, createErr
			}
			return false, fmt.Errorf("reserved node access Secret is missing")
		}
	}
	if err != nil || secret == nil {
		return false, err
	}
	if obj(obj(secret["metadata"])["labels"])["dsx.nvidia.com/simulated-fleet"] != r.Name {
		return false, fmt.Errorf("node access Secret does not belong to fleet %s", r.Name)
	}
	return str(obj(secret["data"])["config.json"]) != "", nil
}

func (c Client) waitForNodeAccess(ctx context.Context, r Request) error {
	for {
		ready, err := c.nodeAccessAvailable(ctx, r, nil)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for DPF bindings in %s/%s: %w", r.Namespace, r.SimulatedNodeAccessSecret, ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}

// The installer owns management-cluster operations. The simulated DPU process
// receives only an image-task allowlist and tenant-cluster Node credentials.
func (c Client) reconcileNodeBoots(ctx context.Context, r Request, p plan, machines map[string]string, verifiedDPUs map[string]bool) error {
	name := r.Name + "-node-images"
	cm, err := c.Kube.Get(ctx, r.Namespace, "configmap", name)
	if err != nil {
		return err
	}
	meta, data := obj(cm["metadata"]), obj(cm["data"])
	if obj(meta["labels"])["dsx.nvidia.com/simulated-fleet"] != r.Name {
		return fmt.Errorf("missing owned workshop image bindings")
	}
	ns, cluster, registry := str(data["namespace"]), str(data["cluster"]), str(data["registry"])
	var bundles map[string]string
	if json.Unmarshal([]byte(str(data["bundles.json"])), &bundles) != nil || ns == "" || cluster == "" || registry == "" {
		return fmt.Errorf("incomplete DPF binding source")
	}
	raw, err := c.Kube.Kubectl(ctx, nil, "-n", r.Namespace, "get", "pods", "-l", "dante.nvidia.com/simulator-fleet="+r.Name, "-o", "json")
	if err != nil {
		return err
	}
	var pods map[string]any
	if err = json.Unmarshal(raw, &pods); err != nil {
		return err
	}
	ip, err := scoutPodIP(pods)
	if err != nil {
		return err
	}
	observed, err := c.request(ctx, http.MethodGet, "http://"+ip+":8093/status", nil)
	if err != nil {
		return err
	}
	sessions := map[string]map[string]any{}
	for _, v := range array(obj(observed["data"])["sessions"]) {
		s := obj(v)
		sessions[str(s["equipment"])] = s
	}
	parents := map[string]device{}
	for _, d := range p.Devices {
		parents[d.Label] = d
	}
	images := map[string]string{}
	for _, d := range p.Devices {
		if d.Parent == "" || d.HostIP == "" {
			continue
		}
		parent, ok := parents[d.Parent]
		if !ok || !isCompute(parent.Kind) {
			return fmt.Errorf("DPU %s has no enrolled host", d.Label)
		}
		deviceName := "device-" + strings.ReplaceAll(strings.ToLower(d.MAC), ":", "-")
		nodeName := "node-" + strings.ReplaceAll(strings.ToLower(parent.MAC), ":", "-") + "-" + deviceName
		resource, err := c.Kube.Get(ctx, ns, "dpus.provisioning.dpu.nvidia.com", nodeName)
		if err != nil {
			return err
		}
		if resource == nil {
			continue
		}
		spec, md, st := obj(resource["spec"]), obj(resource["metadata"]), obj(resource["status"])
		if spec["serialNumber"] != d.Serial || spec["dpuDeviceName"] != deviceName || obj(spec["cluster"])["name"] != cluster {
			return fmt.Errorf("workshop DPF device identity mismatch for %s", d.Label)
		}
		if md["deletionTimestamp"] != nil || str(md["uid"]) == "" || bundles[d.Serial] == "" || spec["bfb"] != bundles[d.Serial] {
			continue
		}
		uid := str(md["uid"])
		if c.AlignDPUCredential != nil && st["phase"] == "Ready" && !verifiedDPUs[uid] {
			address := p.bmcAddress(d.Label)
			if err := c.AlignDPUCredential(ctx, d.MAC, address, d.Port); err != nil {
				return err
			}
			verifiedDPUs[uid] = true
		}
		bundle := ns + "-" + str(spec["bfb"]) + ".bfb"
		cfg := "bfcfg/" + ns + "_" + nodeName + "_" + str(md["uid"])
		if st["bfbFile"] != "/bfb/"+bundle || st["bfCFGFile"] != "/bfb/"+cfg {
			continue
		}
		uri := registry + "/bfb/??" + bundle + "," + cfg + "?/bfb-to-install"
		task := fmt.Sprintf("dsx-image-%x", sha256.Sum256([]byte(d.Serial+"\n"+uri)))
		images[d.Serial] = task
		session := sessions[d.Label]
		boot := obj(session["boot"])
		if boot["task"] != task || boot["serial"] != d.Serial || session["role"] != "dpu" || session["session_stage"] != "succeeded" || session["credential_state"] != "valid" || machines[d.HostIP] == "" || session["machine_id"] != machines[d.HostIP] || boot["machine_id"] != machines[d.HostIP] {
			continue
		}
		started, err := time.Parse(time.RFC3339Nano, str(boot["started"]))
		if err != nil || started.IsZero() || started.After(time.Now().Add(time.Minute)) {
			return fmt.Errorf("invalid boot timestamp for %s", d.Label)
		}
		stamp := started.UTC().Truncate(time.Second).Format(time.RFC3339)
		status := obj(st["agentStatus"])
		if status["lastStartupTime"] == stamp && status["rebootMethod"] == "NoAction" {
			continue
		}
		patch := map[string]any{"metadata": map[string]any{"uid": md["uid"], "resourceVersion": md["resourceVersion"]}, "status": map[string]any{"agentStatus": map[string]string{"lastStartupTime": stamp, "rebootMethod": "NoAction"}}}
		b, _ := json.Marshal(patch)
		if _, err := c.Kube.Kubectl(ctx, b, "-n", ns, "patch", "dpus.provisioning.dpu.nvidia.com", nodeName, "--subresource=status", "--type=merge", "--patch-file=/dev/stdin", "-o", "name"); err != nil {
			// Another controller may update the object between the read and status patch.
			live, getErr := c.Kube.Get(ctx, ns, "dpus.provisioning.dpu.nvidia.com", nodeName)
			if getErr == nil && obj(live["metadata"])["resourceVersion"] != md["resourceVersion"] {
				continue
			}
			return err
		}
	}
	encoded, _ := json.Marshal(images)
	if string(encoded) == str(data["images.json"]) {
		return nil
	}
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"resourceVersion": meta["resourceVersion"]}, "data": map[string]string{"images.json": string(encoded)}})
	_, err = c.Kube.Kubectl(ctx, patch, "-n", r.Namespace, "patch", "cm", name, "--type=merge", "--patch-file=/dev/stdin", "-o", "name")
	return err
}
