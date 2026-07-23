// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestBundledSkillsValidate(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "skills"))
	list, err := List(root)
	if err != nil {
		t.Fatalf("list bundled skills: %v", err)
	}
	if len(list) == 0 {
		t.Fatal("expected bundled skills")
	}

	seenNames := map[string]string{}
	for _, skill := range list {
		if prev, ok := seenNames[skill.Name]; ok {
			t.Fatalf("duplicate skill name %q in %s and %s", skill.Name, prev, skill.Path)
		}
		seenNames[skill.Name] = skill.Path

		raw, err := os.ReadFile(filepath.Join(skill.Path, "SKILL.md"))
		if err != nil {
			t.Fatalf("%s: read SKILL.md: %v", skill.Path, err)
		}
		validateSkillMarkdown(t, skill.Path, string(raw))

		openAIPath := filepath.Join(skill.Path, "agents", "openai.yaml")
		if _, err := os.Stat(openAIPath); err == nil {
			validateYAMLFile(t, openAIPath)
		} else if !os.IsNotExist(err) {
			t.Fatalf("%s: stat agents/openai.yaml: %v", skill.Path, err)
		}
	}
}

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

func validateSkillMarkdown(t *testing.T, path, text string) {
	t.Helper()
	if !strings.HasPrefix(text, "---\n") {
		t.Fatalf("%s: missing frontmatter", path)
	}
	end := strings.Index(text[len("---\n"):], "\n---")
	if end < 0 {
		t.Fatalf("%s: missing frontmatter terminator", path)
	}
	var fm frontmatter
	if err := yaml.Unmarshal([]byte(text[len("---\n"):len("---\n")+end]), &fm); err != nil {
		t.Fatalf("%s: parse frontmatter: %v", path, err)
	}
	if strings.TrimSpace(fm.Name) == "" {
		t.Fatalf("%s: frontmatter missing name", path)
	}
	if strings.TrimSpace(fm.Description) == "" {
		t.Fatalf("%s: frontmatter missing description", path)
	}

	stalePatterns := []*regexp.Regexp{
		regexp.MustCompile(`\bgpu\.Mig\b`),
		regexp.MustCompile(`nvidia\.com/mig-[^\s` + "`" + `]+?\+gfx`),
		regexp.MustCompile(`(?i)gpu_resource_name[^\n` + "`" + `]*\+gfx`),
		regexp.MustCompile(`(?i)profile_gpu_resource_name[^\n` + "`" + `]*\+gfx`),
	}
	for _, re := range stalePatterns {
		if loc := re.FindStringIndex(text); loc != nil {
			t.Fatalf("%s: stale invalid MIG example %q", path, text[loc[0]:loc[1]])
		}
	}
}

func validateYAMLFile(t *testing.T, path string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: read: %v", path, err)
	}
	var doc any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: parse yaml: %v", path, err)
	}
}
