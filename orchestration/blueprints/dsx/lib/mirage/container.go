// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package mirage

import (
	"encoding/json"
	"fmt"
)

const ContainerName = "mirage"

// CheckContainerSlot prevents replacing an unrelated container with the same name.
func CheckContainerSlot(containers []any, owner, fleet string) error {
	for _, raw := range containers {
		c := obj(raw)
		if c["name"] != ContainerName {
			continue
		}
		args, cmd := array(c["args"]), array(c["command"])
		if owner == fleet && len(cmd) == 1 && cmd[0] == "/usr/local/bin/dsx-scout" {
			if len(args) == 2 && args[0] == "mirage" {
				continue
			}
			// Native Scouts and DPU agents leave only the accessory proxy
			// in the fleet slot. Check its mounted fleet route configuration.
			if len(args) >= 3 && args[0] == "proxy" && args[1] == "--config" && args[2] == "/fleet/routes.json" {
				for _, mount := range array(c["volumeMounts"]) {
					if obj(mount)["name"] == fleet && obj(mount)["mountPath"] == "/fleet" {
						return nil
					}
				}
			}
		}
		return fmt.Errorf("container %s already exists outside the %s fleet runtime", ContainerName, fleet)
	}
	return nil
}

func obj(value any) map[string]any { m, _ := value.(map[string]any); return m }
func array(value any) []any        { a, _ := value.([]any); return a }
func str(value any) string         { s, _ := value.(string); return s }

func WithoutNamed(containers []any, names ...string) []any {
	out := make([]any, 0, len(containers))
	for _, c := range containers {
		remove := false
		for _, name := range names {
			if obj(c)["name"] == name {
				remove = true
				break
			}
		}
		if !remove {
			out = append(out, c)
		}
	}
	return out
}

func Container(image string, proxy, host, dpu map[string]any) map[string]any {
	components := map[string]any{"proxy": proxy["args"], "hostScout": host["args"], "dpuAgent": dpu["args"]}
	if host == nil {
		components["hostScoutInIncus"] = true
	}
	children, _ := json.Marshal(components)
	var mounts []any
	seen := map[string]bool{}
	for _, child := range []map[string]any{proxy, host, dpu} {
		for _, mount := range array(child["volumeMounts"]) {
			path := str(obj(mount)["mountPath"])
			if !seen[path] {
				seen[path] = true
				mounts = append(mounts, mount)
			}
		}
	}
	return map[string]any{
		"name": ContainerName, "image": image,
		"command": []any{"/usr/local/bin/dsx-scout"}, "args": []any{"mirage", string(children)},
		"env": append(array(proxy["env"]), array(dpu["env"])...), "volumeMounts": mounts,
		"securityContext": proxy["securityContext"],
		"resources":       map[string]any{"requests": map[string]any{"cpu": "300m", "memory": "384Mi"}, "limits": map[string]any{"cpu": "12", "memory": "2560Mi"}},
		"readinessProbe":  map[string]any{"httpGet": map[string]any{"path": "/readyz", "port": 8094}, "timeoutSeconds": 4, "periodSeconds": 5},
	}
}
