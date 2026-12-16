// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0
package deploy_devlab

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/stratumsim/api"
)

func TestDeployRequiresFullNVL72Inventory(t *testing.T) {
	base, err := os.ReadFile("../../../../../devlab/racks/nvl72/equipment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	incomplete := bytes.Replace(base, []byte("  type: bluefield-dpu\n"), []byte("  type: bluefield-dpu\n  enabled: false\n"), 1)
	for _, tc := range []struct {
		name      string
		data      []byte
		wantError string
	}{{"full", base, ""}, {"one DPU disabled", incomplete, "full NVL72 equipment"}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const filename = "equipment.yaml"
			if err := os.WriteFile(filepath.Join(dir, filename), tc.data, 0600); err != nil {
				t.Fatal(err)
			}
			dataset, err := api.ReadDataset(dir, filename)
			if err != nil {
				t.Fatal(err)
			}
			err = validateRackDataset(dir, filename, dataset.SHA256)
			if tc.wantError == "" && err != nil || tc.wantError != "" && (err == nil || !strings.Contains(err.Error(), tc.wantError)) {
				t.Fatalf("validateRackDataset returned %v, expected %q", err, tc.wantError)
			}
		})
	}
}
