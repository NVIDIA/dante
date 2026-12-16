// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"time"

	"github.com/nvidia/dante/src/dante/pkg/log"
	"gopkg.in/yaml.v3"
)

const spark2Registration = "spark2-registration"
const registrationNamespace = "dpf-operator-system"

//go:embed profiles/spark2-registration-agent.yaml
var registrationAgent []byte

//go:embed profiles/spark2-registration.merge.yaml
var registrationOverlay []byte

func controllerUID(item map[string]any, kind string) string {
	for _, ref := range array(obj(item["metadata"])["ownerReferences"]) {
		r := obj(ref)
		if r["controller"] == true && r["kind"] == kind {
			return str(r["uid"])
		}
	}
	return ""
}

// Resolve the UID chain of the modeled DPUs. NICo also creates a generic
// deployment with nearly identical service names and no GB200 trays.
func registrationDeployment(items []any, fleet map[string]bool) (map[string]any, error) {
	controllers := map[string]map[string]any{}
	for _, raw := range items {
		item := obj(raw)
		meta := obj(item["metadata"])
		if meta["namespace"] != registrationNamespace {
			return nil, fmt.Errorf("unexpected DPF namespace")
		}
		controllers[str(meta["uid"])] = item
	}
	owner := map[string]string{}
	counts := map[string]int{}
	for _, raw := range items {
		d := obj(raw)
		if d["kind"] != "DPU" {
			continue
		}
		set := controllers[controllerUID(d, "DPUSet")]
		uid := controllerUID(set, "DPUDeployment")
		counts[uid]++
		serial := str(obj(d["spec"])["serialNumber"])
		if !fleet[serial] {
			continue
		}
		if _, ok := owner[serial]; ok {
			return nil, fmt.Errorf("multiple DPUs report fleet serial %s", serial)
		}
		owner[serial] = uid
	}
	if len(owner) != len(fleet) {
		return nil, nil
	}
	var deploymentUID string
	for _, uid := range owner {
		if uid == "" || controllers[uid] == nil {
			return nil, nil
		}
		if deploymentUID != "" && deploymentUID != uid {
			return nil, fmt.Errorf("fleet DPUs span multiple DPUDeployments")
		}
		deploymentUID = uid
	}
	d := controllers[deploymentUID]
	if d["kind"] != "DPUDeployment" || counts[deploymentUID] != len(fleet) {
		return nil, fmt.Errorf("DPUDeployment also manages DPUs outside the selected fleet")
	}
	selectors := array(obj(obj(d["spec"])["dpus"])["dpuSets"])
	if len(selectors) == 0 {
		return nil, fmt.Errorf("missing GB200 DPUSet selectors")
	}
	for _, item := range selectors {
		selector := obj(obj(item)["dpuNodeSelector"])
		if obj(selector["matchLabels"])["carbide.nvidia.com/controlled.node.v2-gb200"] != "true" {
			return nil, fmt.Errorf("profile requires the NICo GB200 DPUDeployment")
		}
	}
	return d, nil
}

func (c Client) applyDPFServiceProfile(ctx context.Context, r Request, p plan) error {
	if r.DPFServiceProfile == "" {
		return nil
	}
	if r.DPFServiceProfile != spark2Registration || r.RedfishProviders["dpu-bmc"] != "rust" {
		return fmt.Errorf("registration profile requires the native Rust BMC fleet")
	}
	fleet := map[string]bool{}
	for _, d := range p.Devices {
		if d.Kind == "bluefield-dpu" && d.Parent != "" {
			fleet[d.Serial] = true
		}
	}
	if len(fleet) == 0 || fleet[""] {
		return fmt.Errorf("registration profile requires inventory-bound DPUs")
	}
	for {
		data, err := c.Kube.Kubectl(ctx, nil, "get", "dpus,dpusets,dpudeployments", "-n", registrationNamespace, "-o", "json")
		if err != nil {
			return err
		}
		var list struct{ Items []any }
		if err = json.Unmarshal(data, &list); err != nil {
			return err
		}
		deploy, err := registrationDeployment(list.Items, fleet)
		if err != nil {
			return err
		}
		if deploy != nil {
			var conf, patch map[string]any
			if err := yaml.Unmarshal(registrationAgent, &conf); err != nil {
				return err
			}
			if err := yaml.Unmarshal(registrationOverlay, &patch); err != nil {
				return err
			}
			if err := c.Kube.Apply(ctx, conf); err != nil {
				return err
			}
			meta := obj(deploy["metadata"])
			patch["metadata"] = map[string]any{"resourceVersion": meta["resourceVersion"], "uid": meta["uid"]}
			payload, err := json.Marshal(patch)
			if err != nil {
				return err
			}
			name := str(meta["name"])
			if _, err = c.Kube.Kubectl(ctx, payload, "patch", "dpudeployment", name, "-n", registrationNamespace, "--type=merge", "--patch-file=/dev/stdin"); err != nil {
				return fmt.Errorf("apply %s to %s: %w", spark2Registration, name, err)
			}
			log.Notice(fmt.Sprintf("Applied %s to %s/%s for %d modeled DPUs", spark2Registration, registrationNamespace, name, len(fleet)))
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for DPF ownership of %d inventory-bound DPUs: %w", len(fleet), ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
}
