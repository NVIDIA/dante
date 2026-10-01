// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagecatalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/imagecatalog/types"
)

func TestPublicationReportAtomicallyTracksStatusAndFailures(t *testing.T) {
	directory := t.TempDir()
	result := types.Result{Images: []types.Image{{Key: "auth-callout", Group: "exchange", Reference: "registry.example/auth-callout:0.0.1", Status: "planned"}}, Failures: map[string]string{}}
	if err := writePublicationResult(directory, result); err != nil {
		t.Fatal(err)
	}
	result.Images[0].Status = "unverified"
	result.Failures["exchange"] = "build failed"
	if err := writePublicationResult(directory, result); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(directory, "publication.json"))
	if err != nil {
		t.Fatal(err)
	}
	var actual types.Result
	if err := json.Unmarshal(content, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, result) {
		t.Fatalf("report=%+v expected=%+v", actual, result)
	}
	files, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name() != "publication.json" {
		t.Fatalf("temporary report files leaked: %v", files)
	}
}
