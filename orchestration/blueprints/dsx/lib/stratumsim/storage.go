// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	simruntime "github.com/nvidia/dante/src/dante/pkg/dsx/simulatorruntime"
)

func storageClaim(req Request, dataset, selection string) map[string]any {
	return map[string]any{
		"apiVersion": "v1", "kind": "PersistentVolumeClaim",
		"metadata": metadata(req, req.Name+"-data", dataset, selection),
		"spec": map[string]any{
			"storageClassName": req.DatabaseStorageClass, "accessModes": []string{"ReadWriteOnce"},
			"resources": map[string]any{"requests": map[string]any{"storage": "1Gi"}},
		},
	}
}

func podSpec(deployment map[string]any) map[string]any {
	return objectMap(objectMap(objectMap(deployment["spec"])["template"])["spec"])
}

func persistentDeployment(dep map[string]any) bool {
	volumes, _ := podSpec(dep)["volumes"].([]any)
	for _, v := range volumes {
		if objectMap(v)["name"] == "database" && objectMap(v)["persistentVolumeClaim"] != nil {
			return true
		}
	}
	return false
}

func configurePersistentPod(dep map[string]any, req Request, digest string) {
	pod := podSpec(dep)
	c := objectMap(pod["containers"].([]any)[0])
	database := map[string]any{"name": "database", "mountPath": "/state"}
	work := map[string]any{"name": "bootstrap", "mountPath": "/bootstrap"}
	source := map[string]any{"name": "inventory", "mountPath": "/inventory", "readOnly": true}
	pod["volumes"] = append(pod["volumes"].([]any),
		map[string]any{"name": "database", "persistentVolumeClaim": map[string]any{"claimName": req.Name + "-data"}},
		map[string]any{"name": "bootstrap", "emptyDir": map[string]any{"medium": "Memory"}},
		map[string]any{"name": "inventory", "secret": map[string]any{"secretName": req.Name + "-startup", "defaultMode": 0440}})
	// The stock runtime has no shell. Stage the static Mirage helper once per pod.
	pod["initContainers"] = []any{map[string]any{"name": "prepare-inventory", "image": req.RestoreImage,
		"command":         []string{"/bin/sh", "-ec", `install -d -m 0700 /state/forge && cp /usr/local/bin/dsx-scout /bootstrap/restore && exec /bootstrap/restore prepare-simulator "$@"`, "sh", digest, strconv.FormatBool(req.RedfishCompatibilityProxy)},
		"securityContext": map[string]any{"runAsUser": 65532, "runAsGroup": 65532, "allowPrivilegeEscalation": false},
		"volumeMounts":    []any{work, source, database}}}
	c["volumeMounts"] = append(c["volumeMounts"].([]any), map[string]any{"name": "bootstrap", "mountPath": "/bootstrap", "readOnly": true}, source, database,
		// The stock Forge store validates every ancestor. Expose its owner-only
		// directory directly under / because local-path PVC roots may be shared-write.
		map[string]any{"name": "database", "subPath": "forge", "mountPath": "/forge-state"})
	c["args"] = []string{"--db-mode", "file", "--db-path", "/state/settings.db", "--config", "/bootstrap/runtime.yaml"}
	c["env"] = append(c["env"].([]any), map[string]any{"name": simruntime.Env(req.RuntimeBinary, "STATE_DIR"), "value": "/state"},
		map[string]any{"name": simruntime.Env(req.RuntimeBinary, "FORGE_STATE_DIR"), "value": "/forge-state"})
	args := []string{"/bootstrap/restore", "start-simulator", digest, strconv.Itoa(req.TimeoutSeconds)}
	c["lifecycle"] = map[string]any{"postStart": map[string]any{"exec": map[string]any{"command": append(args, req.Racks...)}}}
}

func (c *EquipmentClient) checkStorageClass(ctx context.Context, name string) error {
	sc, err := c.kube.Get(ctx, "", "storageclass", name)
	if err != nil {
		return err
	}
	if sc["reclaimPolicy"] != "Delete" {
		return fmt.Errorf("storage class %q must exist and use Delete reclaim policy", name)
	}
	return nil
}

func (c *EquipmentClient) checkBoundVolume(ctx context.Context, claim map[string]any) error {
	volume := objectString(objectMap(claim["spec"])["volumeName"])
	if volume == "" {
		return nil
	}
	pv, err := c.kube.Get(ctx, "", "persistentvolume", volume)
	if err != nil {
		return err
	}
	spec := objectMap(pv["spec"])
	ref := objectMap(spec["claimRef"])
	meta := objectMap(claim["metadata"])
	if spec["persistentVolumeReclaimPolicy"] != "Delete" || ref["name"] != meta["name"] || ref["namespace"] != meta["namespace"] || ref["uid"] == nil || ref["uid"] != meta["uid"] {
		return fmt.Errorf("persistent volume %s must belong to the simulator claim and use Delete reclaim policy", volume)
	}
	return nil
}

// The owned configuration marker identifies interrupted teardown even after the PVC is gone.
func (c *EquipmentClient) waitForReclaim(ctx context.Context, namespace, claim string) error {
	for {
		data, err := c.kube.Kubectl(ctx, nil, "get", "persistentvolumes", "-o", "json")
		if err != nil {
			return err
		}
		var list struct {
			Items []struct {
				Spec struct {
					ClaimRef                      struct{ Namespace, Name string }
					PersistentVolumeReclaimPolicy string
				}
			}
		}
		if err := json.Unmarshal(data, &list); err != nil {
			return err
		}
		pending := false
		for _, v := range list.Items {
			if v.Spec.ClaimRef.Namespace == namespace && v.Spec.ClaimRef.Name == claim {
				if v.Spec.PersistentVolumeReclaimPolicy != "Delete" {
					return fmt.Errorf("volume for %s/%s uses Retain; reclamation incomplete", namespace, claim)
				}
				pending = true
			}
		}
		if !pending {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for backing volume of %s/%s to be reclaimed: %w", namespace, claim, ctx.Err())
		case <-time.After(time.Second):
		}
	}
}
