// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package stratumsim

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func TestBootReceiptCredentialStopsBeforeWritesAndUsesOnlyFileMount(t *testing.T) {
	client, cluster, _, req := testClient(t)
	req.BootReceiptAuthSecret = "workshop-boot-receipts"
	if _, err := client.Deploy(context.Background(), req); err == nil || len(cluster.applied) != 0 {
		t.Fatal("missing receipt token must stop before writes", err)
	}
	key := objectKey("stratumsim", "secret", req.BootReceiptAuthSecret)
	cluster.objects[key] = map[string]any{"data": map[string]any{"token": base64.StdEncoding.EncodeToString([]byte("short"))}}
	if _, err := client.Deploy(context.Background(), req); err == nil || len(cluster.applied) != 0 {
		t.Fatal("invalid receipt token must stop before writes", err)
	}
	token := strings.Repeat("private-test-token", 3)
	encoded := base64.StdEncoding.EncodeToString([]byte(token))
	cluster.objects[key] = map[string]any{"data": map[string]any{"token": encoded}}
	if _, err := client.Deploy(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, resource := range cluster.applied {
		raw, _ := json.Marshal(resource)
		if strings.Contains(string(raw), token) || strings.Contains(string(raw), encoded) {
			t.Fatal("receipt credential copied into rendered resources")
		}
		if resource["kind"] != "Deployment" {
			continue
		}
		spec := objectMap(objectMap(objectMap(resource["spec"])["template"])["spec"])
		container := objectMap(spec["containers"].([]any)[0])
		sourceID := false
		for _, value := range container["env"].([]any) {
			env := objectMap(value)
			if env["name"] == "STRATUMSIM_BOOT_RECEIPT_SOURCE_ID" {
				sourceID = objectMap(objectMap(env["valueFrom"])["fieldRef"])["fieldPath"] == "metadata.uid" && env["value"] == nil
			}
		}
		for _, value := range spec["volumes"].([]any) {
			secret := objectMap(objectMap(value)["secret"])
			if secret["secretName"] == req.BootReceiptAuthSecret && sourceID {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("receipt Secret volume and downward API source identity missing")
	}
}

func TestBootReceiptCredentialDryRunHasNoReads(t *testing.T) {
	client, cluster, _, req := testClient(t)
	client.dryRun = true
	req.BootReceiptAuthSecret = "workshop-boot-receipts"
	if _, err := client.Deploy(context.Background(), req); err != nil || cluster.reads != 0 || len(cluster.applied) != 0 {
		t.Fatal("dry-run touched receipt credentials", err)
	}
	req.BootReceiptAuthSecret = "invalid/name"
	if _, err := client.Deploy(context.Background(), req); err == nil {
		t.Fatal("invalid receipt Secret name accepted")
	}
}
