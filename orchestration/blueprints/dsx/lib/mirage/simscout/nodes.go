// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package simscout

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const simulationOwner = "dsx.nvidia.com/simulated-fleet"

type nodeBinding struct {
	Name, Device, Cluster, BFB, UEFI, BSP string
	StockForge                            bool `json:"stock_forge,omitempty"`
}
type nodeConfig struct {
	Fleet, Tenant  string
	KubeletManaged bool
	Devices        map[string]nodeBinding // keyed by admitted StratumSIM serial
}
type nodeAPI struct {
	origin    string
	client    *http.Client
	tokenFile string
}
type virtualNodes struct {
	nodeConfig
	tenantAPI  nodeAPI
	imagesFile string
}

func openNodeAPI(dir, prefix, origin string) (nodeAPI, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nodeAPI{}, fmt.Errorf("invalid %s cluster endpoint", prefix)
	}
	ca, e := os.ReadFile(filepath.Join(dir, prefix+".crt"))
	if e != nil {
		return nodeAPI{}, e
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nodeAPI{}, fmt.Errorf("invalid %s CA", prefix)
	}
	return nodeAPI{origin, &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}}}, filepath.Join(dir, prefix+".token")}, nil
}

var errNodeBindingsPending = errors.New("waiting for projected DPU bindings")

// ConfigureVirtualNodes is called before admitting workers. On a cold site,
// the registry of DPU identities appears only after the workers enroll.
func (r *Runtime) ConfigureVirtualNodes(dir string) error {
	r.nodeAccessDir = dir
	_, err := r.nodeBindings()
	if errors.Is(err, errNodeBindingsPending) {
		return nil
	}
	return err
}

func (r *Runtime) nodeBindings() (*virtualNodes, error) {
	r.nodesMu.Lock()
	defer r.nodesMu.Unlock()
	if r.nodeAccessDir == "" || r.nodes != nil {
		return r.nodes, nil
	}
	dir := r.nodeAccessDir
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err == nil && len(data) == 0 {
		return nil, errNodeBindingsPending
	}
	if err != nil {
		return nil, err
	}
	v := &virtualNodes{imagesFile: filepath.Join(dir, "images.json")}
	if err := json.Unmarshal(data, &v.nodeConfig); err != nil {
		return nil, err
	}
	if v.Fleet == "" || len(v.Devices) == 0 {
		return nil, errors.New("incomplete simulated node configuration")
	}
	if !v.KubeletManaged {
		if v.tenantAPI, err = openNodeAPI(dir, "tenant", v.Tenant); err != nil {
			return nil, err
		}
	}
	r.nodes = v
	return v, nil
}

func (api nodeAPI) request(ctx context.Context, method, path string, body any) (map[string]any, error) {
	var raw []byte
	var e error
	if body != nil {
		raw, e = json.Marshal(body)
		if e != nil {
			return nil, e
		}
	}
	req, e := http.NewRequestWithContext(ctx, method, api.origin+path, bytes.NewReader(raw))
	if e != nil {
		return nil, e
	}
	token, e := os.ReadFile(api.tokenFile)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	if body != nil {
		req.Header.Set("Content-Type", "application/merge-patch+json")
	}
	res, e := api.client.Do(req)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s returned %d", method, path, res.StatusCode)
	}
	var out map[string]any
	e = json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(&out)
	return out, e
}

// The installer publishes the exact image task for each current DPF object.
func (v *virtualNodes) currentBoot(receipt simulatedBoot) (nodeBinding, error) {
	n, ok := v.Devices[receipt.Serial]
	if !ok {
		return n, errors.New("unbound DPU serial")
	}
	data, err := os.ReadFile(v.imagesFile)
	if err != nil {
		return n, err
	}
	var images map[string]string
	if err = json.Unmarshal(data, &images); err != nil {
		return n, err
	}
	if !imageTaskID.MatchString(receipt.Task) || images[receipt.Serial] != receipt.Task {
		return n, errors.New("image task differs from the installer binding")
	}
	return n, nil
}

func (r *Runtime) reportVirtualNode(ctx context.Context, w *worker) error {
	if w.host.DPU == nil || w.record.Stage != "succeeded" || w.record.MachineID != w.host.DPU.MachineID {
		return nil
	}
	v, err := r.nodeBindings()
	if err != nil || v == nil {
		return err
	}
	var receipt simulatedBoot
	e := r.store.read(digest(w.host.Label)+".boot.json", &receipt)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if receipt.Serial != w.host.Serial || receipt.Machine != w.record.MachineID {
		return errors.New("boot record belongs to another machine")
	}
	n, e := v.currentBoot(receipt)
	if e != nil {
		return e
	}
	if e = r.probe(ctx, w.host); e != nil {
		return e
	}
	w.bootReceipt.Store(&receipt)
	if v.KubeletManaged {
		// The node kubelet is the sole publisher of capacity and workload status.
		return nil
	}
	nodePath := "/api/v1/nodes/" + url.PathEscape(n.Name)
	node, e := v.tenantAPI.request(ctx, "GET", nodePath, nil)
	if e != nil {
		return e
	}
	meta, spec := obj(node["metadata"]), obj(node["spec"])
	tainted := false
	for _, t := range list(spec["taints"]) {
		if obj(t)["key"] == simulationOwner && obj(t)["value"] == v.Fleet && obj(t)["effect"] == "NoSchedule" {
			tainted = true
		}
	}
	if !tainted || spec["unschedulable"] != true || obj(meta["labels"])[simulationOwner] != v.Fleet || obj(meta["annotations"])["dsx.nvidia.com/device-serial"] != receipt.Serial {
		return errors.New("simulated Node ownership or scheduling isolation changed")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	conditions := list(obj(node["status"])["conditions"])
	ready := map[string]any{}
	for _, c := range conditions {
		if obj(c)["type"] == "Ready" {
			ready = obj(c)
			break
		}
	}
	if len(ready) == 0 {
		conditions = append(conditions, ready)
	}
	if ready["status"] != "True" {
		ready["lastTransitionTime"] = now
	}
	ready["type"] = "Ready"
	ready["status"] = "True"
	ready["lastHeartbeatTime"] = now
	ready["reason"] = "SimulatedDPURunning"
	ready["message"] = "DSX OS Sim verified the enrolled device and modeled boot. Workload capacity is zero."
	zero := map[string]string{"cpu": "0", "memory": "0", "pods": "0"}
	_, e = v.tenantAPI.request(ctx, "PATCH", nodePath+"/status", map[string]any{"metadata": map[string]any{"resourceVersion": meta["resourceVersion"]}, "status": map[string]any{"capacity": zero, "allocatable": zero, "conditions": conditions}})
	return e
}
