// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package core

import (
	"bytes"
	"encoding/json"
	"github.com/nvidia/dante/src/dante/pkg/secrets"
	"github.com/nvidia/dante/src/dante/tasks"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestCheckpointSecretsRoundTripAndMissingStoreFailsClosed(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "reports", "run")
	secrets.Add("synthetic-checkpoint-sentinel")
	raw := []byte(`{"results":{"Password":"synthetic-checkpoint-password","Output":"url=synthetic-checkpoint-sentinel","Number":9007199254740993},"nested":[{"token":["composite-secret"]}]}`)
	protected, err := transformCheckpoint(raw, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"synthetic-checkpoint-password", "synthetic-checkpoint-sentinel", "composite-secret"} {
		if bytes.Contains(protected, []byte(s)) {
			t.Fatal("plaintext secret in checkpoint")
		}
	}
	path := checkpointSecretsPath(dir)
	s, err := os.Stat(path)
	if err != nil || s.Mode().Perm() != 0600 {
		t.Fatal("credential store is not private")
	}
	restored, err := transformCheckpoint(protected, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	json.Unmarshal(raw, &a)
	json.Unmarshal(restored, &b)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("resume state changed")
	}
	os.Remove(path)
	if _, err := transformCheckpoint(protected, dir, true); err == nil {
		t.Fatal("missing credentials silently accepted")
	}
}

func TestCheckpointRespectsCompositeAndNumericSecretTags(t *testing.T) {
	type record struct {
		Pin    int            `json:"opaque" secret:"true"`
		Bundle map[string]any `json:"bundle" secret:"true"`
	}
	v := record{749231, map[string]any{"arbitrary_key": []any{17, "synthetic-composite-sentinel"}}}
	raw, _ := json.Marshal(v)
	dir := filepath.Join(t.TempDir(), "report")
	sealed, err := transformCheckpoint(raw, dir, false, secrets.JSONSecretPaths(v))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("749231")) || bytes.Contains(sealed, []byte("synthetic-composite-sentinel")) {
		t.Fatal("tagged credential leaked")
	}
	restored, err := transformCheckpoint(sealed, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var out record
	if err = json.Unmarshal(restored, &out); err != nil {
		t.Fatal(err)
	}
	if out.Pin != v.Pin {
		t.Fatal("numeric credential not restored")
	}
}

func TestRetryTasksOnlyUseActiveWorkflow(t *testing.T) {
	c := tasks.WorkflowConfig{WorkflowName: "deploy", Workflows: tasks.WorkflowMap{
		"deploy":  {{Name: "deploy-nico"}, {Name: "deploy-rms"}, {Name: "deploy-nico"}},
		"destroy": {{Name: "destroy-nico"}},
	}}
	if got := configuredRetryTasks(c); !reflect.DeepEqual(got, []string{"deploy-nico", "deploy-rms"}) {
		t.Fatalf("unexpected retry tasks: %v", got)
	}
	c.WorkflowName = "unknown"
	if got := configuredRetryTasks(c); len(got) != 0 {
		t.Fatalf("unknown workflow allowed retries: %v", got)
	}
}

func TestCheckpointMarkersAreTaskDataAndStoreCanMove(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "before", "reports", "run")
	raw := []byte(`{"data":{"$dante_private_checkpoint_value":"literal-task-value"},"Password":"synthetic-relocated-credential","id":9007199254740993}`)
	sealed, err := transformCheckpoint(raw, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(root, "after")
	if err := os.Rename(filepath.Join(root, "before"), moved); err != nil {
		t.Fatal(err)
	}
	restored, err := transformCheckpoint(sealed, filepath.Join(moved, "reports", "run"), true)
	if err != nil {
		t.Fatal(err)
	}
	var want, got map[string]json.RawMessage
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(restored, &got); err != nil {
		t.Fatal(err)
	}
	for key, value := range want {
		var a, b bytes.Buffer
		json.Compact(&a, value)
		json.Compact(&b, got[key])
		if !bytes.Equal(a.Bytes(), b.Bytes()) {
			t.Fatalf("changed checkpoint field %s", key)
		}
	}
}
