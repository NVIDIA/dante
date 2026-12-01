// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package nico_factory

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const scoutBootstrapPath = "/bootstrap/config.json"

func scoutPayloadDigest(payload []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(payload))
}

func (c Client) scoutCADigest(ctx context.Context, r Request) (string, error) {
	secret, err := c.Kube.Get(ctx, r.Namespace, "secret", r.CoreCASecret)
	if err != nil {
		return "", err
	}
	pem, err := base64.StdEncoding.DecodeString(str(obj(secret["data"])["ca.crt"]))
	if err != nil || len(pem) == 0 {
		return "", fmt.Errorf("the Scout startup requires the current Core CA")
	}
	return scoutPayloadDigest(pem), nil
}

// A startup file is authorized by the same durable, site-scoped admission
// intent as the HTTP deployment. Never adopt or overwrite another payload.
func (c Client) scoutBootstrapConfig(ctx context.Context, r Request, p plan) (string, error) {
	cm, err := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name+"-scout-config")
	if err != nil || cm == nil {
		return "", err
	}
	if err := own(cm, r); err != nil {
		return "", err
	}
	payload := str(obj(cm["data"])["config.json"])
	digest := scoutPayloadDigest([]byte(payload))
	marker, err := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name+"-enrollment")
	if err != nil {
		return "", err
	}
	if err := own(marker, r); err != nil {
		return "", err
	}
	annotations := obj(obj(cm["metadata"])["annotations"])
	caDigest, err := c.scoutCADigest(ctx, r)
	if err != nil {
		return "", err
	}
	if payload == "" || !json.Valid([]byte(payload)) || annotations[fingerprintKey] != p.Fingerprint || annotations["dante.nvidia.com/scout-config-sha256"] != digest || marker == nil || obj(marker["data"])["fingerprint"] != p.Fingerprint || obj(marker["data"])["config_sha256"] != digest {
		return "", fmt.Errorf("the Scout startup configuration does not match its owned admission intent")
	}
	if annotations["dante.nvidia.com/scout-ca-sha256"] != caDigest {
		return "", fmt.Errorf("the Core CA differs from the saved Scout startup identity")
	}
	return digest, nil
}

func (c Client) prepareScoutBootstrap(ctx context.Context, r Request, p plan, payload []byte, marker map[string]any, sessions []any, roles map[string]string) (bool, error) {
	digest := scoutPayloadDigest(payload)
	if err := own(marker, r); err != nil {
		return false, err
	}
	cm, err := c.Kube.Get(ctx, r.Namespace, "configmap", r.Name+"-scout-config")
	if err != nil {
		return false, err
	}
	if err := own(cm, r); err != nil {
		return false, err
	}
	caDigest, err := c.scoutCADigest(ctx, r)
	if err != nil {
		return false, err
	}
	if cm != nil {
		annotations := obj(obj(cm["metadata"])["annotations"])
		if obj(cm["data"])["config.json"] != string(payload) || annotations[fingerprintKey] != p.Fingerprint || annotations["dante.nvidia.com/scout-config-sha256"] != digest || annotations["dante.nvidia.com/scout-ca-sha256"] != caDigest {
			return false, fmt.Errorf("the saved Scout payload or CA differs; startup configuration was not changed")
		}
	}
	dep, config, err := c.preflight(ctx, r, p)
	if err != nil {
		return false, err
	}
	installed := scoutBootstrapInstalled(dep, r)
	if marker != nil && obj(marker["data"])["fingerprint"] != p.Fingerprint {
		return false, fmt.Errorf("existing Scout admission belongs to another fleet identity")
	}
	if len(sessions) == 0 && marker != nil && obj(marker["data"])["phase"] != "prepared" {
		return false, fmt.Errorf("prior Scout submission has no sessions; inspect persistent Scout state before explicit recovery, registration was not replayed")
	}
	if len(sessions) > 0 {
		if marker == nil || len(sessions) != len(roles) {
			return false, fmt.Errorf("existing Scout sessions lack this fleet's complete admission evidence")
		}
		seen := map[string]bool{}
		machines := map[string]bool{}
		generation := float64(0)
		for _, raw := range sessions {
			s := obj(raw)
			label := str(s["equipment"])
			if roles[label] == "" || seen[label] || s["role"] != roles[label] || s["session_stage"] != "succeeded" || s["credential_state"] != "valid" || str(s["machine_id"]) == "" || s["action_state"] == "unknown" || s["action_state"] == "rejected" {
				return false, fmt.Errorf("cannot recover Scout startup without complete, unambiguous saved sessions")
			}
			seen[label] = true
			id := str(s["machine_id"])
			current, ok := s["deployment_generation"].(float64)
			if !ok || current <= 0 || machines[id] || (generation != 0 && generation != current) {
				return false, fmt.Errorf("saved Scout sessions do not share one valid deployment generation and unique machine identities")
			}
			machines[id], generation = true, current
			if !installed && s["action_state"] != "idle" {
				return false, fmt.Errorf("wait for all native Scout actions to become idle before changing startup configuration")
			}
		}
	}
	if marker == nil {
		marker = map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name+"-enrollment", r.Namespace), "data": map[string]any{"fingerprint": p.Fingerprint, "phase": "prepared", "config_sha256": digest}}
		data, _ := json.Marshal(marker)
		if _, err := c.Kube.Kubectl(ctx, data, "create", "-f", "-"); err != nil {
			return false, err
		}
	} else if prior := str(obj(marker["data"])["config_sha256"]); prior != "" && prior != digest {
		return false, fmt.Errorf("the Scout payload differs from its recorded admission; no startup configuration was changed")
	} else if prior == "" {
		obj(marker["data"])["config_sha256"] = digest
		data, _ := json.Marshal(marker)
		if _, err := c.Kube.Kubectl(ctx, data, "replace", "-f", "-"); err != nil {
			return false, err
		}
	}
	if cm == nil {
		cm = map[string]any{"apiVersion": "v1", "kind": "ConfigMap", "metadata": meta(r, r.Name+"-scout-config", r.Namespace), "data": map[string]any{"config.json": string(payload)}}
		obj(cm["metadata"])["annotations"] = map[string]any{fingerprintKey: p.Fingerprint, "dante.nvidia.com/scout-config-sha256": digest, "dante.nvidia.com/scout-ca-sha256": caDigest}
		data, _ := json.Marshal(cm)
		if _, err := c.Kube.Kubectl(ctx, data, "create", "-f", "-"); err != nil {
			return false, err
		}
	} else if err := own(cm, r); err != nil {
		return false, err
	} else if obj(cm["data"])["config.json"] != string(payload) {
		return false, fmt.Errorf("the saved Scout configuration differs; it was not overwritten")
	}
	if _, err := c.scoutBootstrapConfig(ctx, r, p); err != nil {
		return false, err
	}
	if installed {
		return false, nil
	}
	if err := c.install(ctx, r, p, dep, config); err != nil {
		return false, err
	}
	return true, nil
}

func scoutBootstrapInstalled(dep map[string]any, r Request) bool {
	spec := obj(obj(obj(dep["spec"])["template"])["spec"])
	volume := false
	for _, raw := range array(spec["volumes"]) {
		v := obj(raw)
		volume = volume || (v["name"] == r.Name+"-scout-config" && obj(v["configMap"])["name"] == r.Name+"-scout-config")
	}
	for _, raw := range array(spec["containers"]) {
		container := obj(raw)
		mounted := false
		for _, raw := range array(container["volumeMounts"]) {
			m := obj(raw)
			mounted = mounted || (m["name"] == r.Name+"-scout-config" && m["mountPath"] == "/bootstrap" && m["readOnly"] == true)
		}
		if volume && mounted && container["name"] == r.Name+"-scout" && obj(obj(dep["spec"])["strategy"])["type"] == "Recreate" {
			args := array(container["args"])
			for i := 0; i+1 < len(args); i++ {
				if args[i] == "--config" && args[i+1] == scoutBootstrapPath {
					return true
				}
			}
		}
	}
	return false
}

func (c Client) verifyScoutGeneration(ctx context.Context, base string, sessions []any) error {
	expected := float64(0)
	for _, raw := range sessions {
		generation, ok := obj(raw)["deployment_generation"].(float64)
		if !ok || generation <= 0 || (expected != 0 && expected != generation) {
			return fmt.Errorf("saved Scout sessions have inconsistent deployment generations")
		}
		expected = generation
	}
	readCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		inventory, err := c.request(readCtx, http.MethodGet, base+"/api/v1/datacenter/inventory", nil)
		if err == nil && obj(inventory["data"])["loaded"] == true {
			generation, ok := obj(obj(inventory["data"])["inventory"])["deployment_generation"].(float64)
			if !ok || generation <= 0 || (expected != 0 && generation != expected) {
				return fmt.Errorf("active Scout inventory does not match the saved session generation; no admission was replayed")
			}
			return nil
		}
		var responseError *scoutHTTPError
		if errors.As(err, &responseError) && responseError.Status >= 400 && responseError.Status < 500 {
			return err
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-readCtx.Done():
			timer.Stop()
			return fmt.Errorf("failed to obtain Scout startup inventory: %w", readCtx.Err())
		case <-timer.C:
		}
	}
}
