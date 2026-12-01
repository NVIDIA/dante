// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stratumsim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestInitialUEFISeedRequiresExistingSecretAndNeverCopiesItsValue(t *testing.T) {
	client, cluster, _, req := testClient(t)
	req.InitialUEFIPasswordSecret = "workshop-uefi-seed"
	if _, err := client.Deploy(context.Background(), req); err == nil || len(cluster.applied) != 0 {
		t.Fatal("missing seed Secret must stop before deployment writes", err)
	}
	cluster.objects[objectKey("stratumsim", "secret", req.InitialUEFIPasswordSecret)] = map[string]any{"data": map[string]any{"password": "c2VlZC1tdXN0LW5vdC1iZS1jb3BpZWQ="}}
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, doc := range cluster.applied {
		raw, _ := json.Marshal(doc)
		if strings.Contains(string(raw), "c2VlZC1tdXN0LW5vdC1iZS1jb3BpZWQ=") {
			t.Fatal("seed value copied into rendered resources")
		}
		if doc["kind"] != "Deployment" {
			continue
		}
		containers := objectMap(objectMap(objectMap(doc["spec"])["template"])["spec"])["containers"].([]any)
		for _, entry := range objectMap(containers[0])["env"].([]any) {
			env := objectMap(entry)
			if env["name"] != "STRATUMSIM_INITIAL_UEFI_PASSWORD" {
				continue
			}
			ref := objectMap(objectMap(env["valueFrom"])["secretKeyRef"])
			if ref["name"] != req.InitialUEFIPasswordSecret || ref["key"] != "password" || env["value"] != nil {
				t.Fatal("seed must use the explicit Secret reference", env)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("initial UEFI seed reference missing")
	}
}

func TestInitialUEFISeedDryRunDoesNotReadSecret(t *testing.T) {
	client, cluster, _, req := testClient(t)
	client.dryRun = true
	req.InitialUEFIPasswordSecret = "workshop-uefi-seed"
	result, err := client.Deploy(context.Background(), req)
	if err != nil || !result.Planned || cluster.reads != 0 || len(cluster.applied) != 0 {
		t.Fatal("dry run touched cluster seed state", err)
	}
	req.InitialUEFIPasswordSecret = "not/a/secret"
	if _, err := client.Deploy(context.Background(), req); err == nil {
		t.Fatal("invalid Secret name accepted")
	}
}
