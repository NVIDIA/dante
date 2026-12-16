// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRMSRevisionApplyPollAndSave(t *testing.T) {
	c := &controller{current: fresh(), changed: make(chan struct{}), revisions: map[string]configuration{}, filename: filepath.Join(t.TempDir(), "applied.json")}
	created, err := c.revision("POST", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	id := str(created, "revision-id")
	request := httptest.NewRequest("PATCH", "/nvue_v1/cluster?rev="+id, nil)
	if _, handled, err := c.management(request, object{"state": "enabled"}); err != nil || !handled {
		t.Fatalf("prepare cluster revision: handled=%v, err=%v", handled, err)
	}
	if _, err := c.revision("PATCH", id, object{"state": "apply"}); err != nil {
		t.Fatal(err)
	}
	for _, selected := range []string{id, "applied"} {
		response, err := c.revision("GET", selected, nil)
		if err != nil || response["state"] != "applied" {
			t.Fatalf("RMS cannot recognize applied revision %s: %v, %v", selected, response, err)
		}
	}
	if _, err := c.revision("PATCH", "applied", object{"state": "save"}); err != nil {
		t.Fatalf("save applied revision: %v", err)
	}
	data, err := os.ReadFile(c.filename)
	if err != nil {
		t.Fatal(err)
	}
	var saved configuration
	if err := json.Unmarshal(data, &saved); err != nil || saved.Cluster != "enabled" {
		t.Fatalf("applied cluster was not persisted: %v, %v", saved.Cluster, err)
	}
}
