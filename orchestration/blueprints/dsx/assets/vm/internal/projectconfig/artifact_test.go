// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package projectconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nvidia/dante/src/vm/internal/vmdconfig"
)

func TestArtifactBundleProjectAndRequestConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), Filename)
	for _, tag := range []string{"", "bundle-1.0.3", "_UPPER..01.", strings.Repeat("A", 128)} {
		content := "artifact-registry: nvcr.io/org/team\nartifact-publish: false\nartifact-tag: " + tag + "\n"
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		config, err := Load(path)
		if err != nil || config.VMDConfig.ArtifactTag != tag || config.VMDConfig.ArtifactPublish {
			t.Fatalf("bundle configuration: %+v %v", config, err)
		}
		wire, err := json.Marshal(config.VMDConfig)
		if err != nil {
			t.Fatal(err)
		}
		var received vmdconfig.VMDConfig
		if err := json.Unmarshal(wire, &received); err != nil || received.ArtifactTag != tag {
			t.Fatalf("request serialization lost the bundle tag: %+v %v", received, err)
		}
		if err := received.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArtifactBundleProjectRejectsWritableOrInvalidSelections(t *testing.T) {
	for _, content := range []string{
		"artifact-tag: bundle-1.0.3\n",
		"artifact-registry: nvcr.io/org/team\nartifact-tag: bundle-1.0.3\nartifact-publish: true\n",
		"artifact-registry: nvcr.io/org/team\nartifact-tag: invalid/tag\n",
	} {
		path := filepath.Join(t.TempDir(), Filename)
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Fatalf("invalid artifact bundle configuration accepted: %s", content)
		}
	}
}
