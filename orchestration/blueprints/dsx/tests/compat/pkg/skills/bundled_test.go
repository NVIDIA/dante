// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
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
