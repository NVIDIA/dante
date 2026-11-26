// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
)

func TestExportRejectsDestinationAtSkillsRoot(t *testing.T) {
	root := createTestSkillsRoot(t)

	err := Export(root, root)

	if err == nil {
		t.Fatal("expected export to reject destination at source root")
	}
	if !strings.Contains(err.Error(), "destination must not be the source or a subdirectory of it") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExportRejectsDestinationInsideSkillsRoot(t *testing.T) {
	root := createTestSkillsRoot(t)
	dest := filepath.Join(root, "exported")

	err := Export(root, dest)

	if err == nil {
		t.Fatal("expected export to reject destination inside source root")
	}
	if !strings.Contains(err.Error(), "destination must not be the source or a subdirectory of it") {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, statErr := os.Stat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("destination should be rejected before creation, stat error: %v", statErr)
	}
}

func TestExportAllowsDestinationOutsideSkillsRoot(t *testing.T) {
	root := createTestSkillsRoot(t)
	dest := filepath.Join(t.TempDir(), "exported")

	if err := Export(root, dest); err != nil {
		t.Fatalf("export outside source root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "aws", "example", "SKILL.md")); err != nil {
		t.Fatalf("expected exported skill: %v", err)
	}
}

func TestExportCollectionWritesNamedCollection(t *testing.T) {
	root := createTestCollectionRoot(t)
	dest := filepath.Join(t.TempDir(), "workspace", "skills")

	assert.NilError(t, ExportCollection(root, "nemoclaw", dest))
	_, err := os.Stat(filepath.Join(dest, "nemoclaw", "exercise-nemoclaw-workflows", "SKILL.md"))
	assert.NilError(t, err)
}

func TestExportCollectionRejectsPathLikeCollectionName(t *testing.T) {
	root := createTestCollectionRoot(t)
	dest := filepath.Join(t.TempDir(), "workspace", "skills")

	for _, collection := range []string{"../nemoclaw", `nested\nemoclaw`} {
		err := ExportCollection(root, collection, dest)
		assert.Assert(t, err != nil, "expected path-like collection name %q to be rejected", collection)
		assert.ErrorContains(t, err, "invalid skill collection")
	}
}

func createTestSkillsRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, provider := range []string{"aws", "azure", "csp"} {
		skillDir := filepath.Join(root, provider, "example")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatalf("create test skill dir: %v", err)
		}
		content := "---\nname: example\ndescription: test skill\n---\n"
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatalf("write test skill: %v", err)
		}
	}
	return root
}

func createTestCollectionRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	skillDir := filepath.Join(root, "exercise-nemoclaw-workflows")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatalf("create test collection dir: %v", err)
	}
	content := "---\nname: exercise-nemoclaw-workflows\ndescription: test skill\n---\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatalf("write test collection skill: %v", err)
	}
	return root
}

func TestSingleBlueprintCollectionDoesNotRequireCloudProviderSkills(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "selected", "example")
	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "SKILL.md"), []byte("---\nname: example\ndescription: Selected blueprint example\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Provider != "selected" {
		t.Fatalf("unexpected skill collections: %+v", list)
	}
}
