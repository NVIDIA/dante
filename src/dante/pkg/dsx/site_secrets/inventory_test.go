// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"context"
	"strings"
	"testing"
)

const workloadYAML = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: api}
spec:
  template:
    spec:
      initContainers: [{name: init, image: "nvcr.io/org/team/init:1.0"}]
      containers:
        - {name: api, image: "nvcr.io/org/team/api:2.1"}
        - {name: sidecar, image: "nvcr.io/org/team/api:2.1"}
---
apiVersion: batch/v1
kind: CronJob
metadata: {name: job}
spec: {jobTemplate: {spec: {template: {spec: {containers: [{name: j, image: "registry.example.com/tools/kubectl:1.34"}]}}}}}
`

// The inventory lists each image of the rendered manifests once, and each
// chart that an Application fetches with its version.
func TestInventoryListsImagesAndRemoteCharts(t *testing.T) {
	inventory, err := Client{host: renderedHost{}, helm: &fakeHelm{out: workloadYAML}}.Inventory(context.Background(), site1)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(inventory.Images, " "); got != "nvcr.io/org/team/api:2.1 nvcr.io/org/team/init:1.0 registry.example.com/tools/kubectl:1.34" {
		t.Fatalf("images = %s", got)
	}
	if len(inventory.Charts) != 1 || inventory.Charts[0] != (Chart{Application: "nico-rest", RepoURL: "https://charts.example.com", Chart: "nico-rest", Version: "1.2.3"}) {
		t.Fatalf("charts = %+v", inventory.Charts)
	}
	// A source it cannot read would hide images: the inventory fails.
	if _, err := (Client{host: fakeHost{}, helm: &fakeHelm{}}).Inventory(context.Background(), site1); err == nil || !strings.Contains(err.Error(), "Kustomize") {
		t.Fatalf("unreadable source: err = %v", err)
	}
	if inventory, err := (Client{DryRun: true}).Inventory(context.Background(), site1); err != nil || len(inventory.Images) != 0 {
		t.Fatalf("dry-run: %+v %v", inventory, err)
	}
}
