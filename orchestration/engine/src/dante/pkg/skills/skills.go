// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package skills

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const EnvSkillsDir = "DANTE_SKILLS_DIR"

type Skill struct {
	Provider    string
	Name        string
	Description string
	Path        string
}

type frontmatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

func ResolveRoot() (string, error) {
	if env := strings.TrimSpace(os.Getenv(EnvSkillsDir)); env != "" {
		return requireSkillsRoot(env)
	}

	candidates := []string{}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "src", "skills"),
			filepath.Join(cwd, "..", "skills"),
			filepath.Join(cwd, "..", "..", "skills"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "skills"),
			filepath.Join(exeDir, "..", "skills"),
			filepath.Join(exeDir, "..", "src", "skills"),
			filepath.Join(exeDir, "..", "dante", "src", "skills"),
			filepath.Join(exeDir, "..", "..", "src", "skills"),
		)
	}
	candidates = append(candidates, "/dante/src/skills")

	for _, candidate := range candidates {
		if root, err := requireSkillsRoot(candidate); err == nil {
			return root, nil
		}
	}
	return "", fmt.Errorf("could not locate Dante bundled skills; set %s to the skills directory", EnvSkillsDir)
}

func ResolveCollectionRoot(collection string) (string, error) {
	collection, err := cleanCollectionName(collection)
	if err != nil {
		return "", err
	}

	candidates := []string{}
	if root, err := ResolveRoot(); err == nil {
		candidates = append(candidates, filepath.Join(root, collection))
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(cwd, "src", "skills", collection),
			filepath.Join(cwd, "src", "dante", "tasks", collection, "skills"),
			filepath.Join(cwd, "skills", collection),
			filepath.Join(cwd, "tasks", collection, "skills"),
			filepath.Join(cwd, "..", "skills", collection),
			filepath.Join(cwd, "..", "tasks", collection, "skills"),
			filepath.Join(cwd, "..", "..", "skills", collection),
		)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "skills", collection),
			filepath.Join(exeDir, "tasks", collection, "skills"),
			filepath.Join(exeDir, "..", "skills", collection),
			filepath.Join(exeDir, "..", "tasks", collection, "skills"),
			filepath.Join(exeDir, "..", "src", "skills", collection),
			filepath.Join(exeDir, "..", "src", "dante", "tasks", collection, "skills"),
			filepath.Join(exeDir, "..", "dante", "src", "skills", collection),
			filepath.Join(exeDir, "..", "dante", "src", "dante", "tasks", collection, "skills"),
			filepath.Join(exeDir, "..", "..", "src", "skills", collection),
			filepath.Join(exeDir, "..", "..", "src", "dante", "tasks", collection, "skills"),
		)
	}
	candidates = append(candidates,
		filepath.Join("/dante", "src", "skills", collection),
		filepath.Join("/dante", "src", "dante", "tasks", collection, "skills"),
	)

	for _, candidate := range candidates {
		if root, err := requireSkillCollectionRoot(candidate); err == nil {
			return root, nil
		}
	}
	return "", fmt.Errorf("could not locate Dante skill collection %q", collection)
}

func List(root string) ([]Skill, error) {
	root, err := requireSkillsRoot(root)
	if err != nil {
		return nil, err
	}

	providers, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	out := []Skill{}
	for _, providerEntry := range providers {
		if !providerEntry.IsDir() {
			continue
		}
		provider := providerEntry.Name()
		providerDir := filepath.Join(root, provider)
		entries, err := os.ReadDir(providerDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			skillDir := filepath.Join(providerDir, entry.Name())
			skillPath := filepath.Join(skillDir, "SKILL.md")
			fm, err := readFrontmatter(skillPath)
			if err != nil {
				return nil, err
			}
			out = append(out, Skill{
				Provider:    provider,
				Name:        fm.Name,
				Description: fm.Description,
				Path:        skillDir,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Provider == out[j].Provider {
			return out[i].Name < out[j].Name
		}
		return out[i].Provider < out[j].Provider
	})
	return out, nil
}

func ExportCollection(root, collection, dest string) error {
	root, err := requireSkillCollectionRoot(root)
	if err != nil {
		return err
	}
	collection, err = cleanCollectionName(collection)
	if err != nil {
		return err
	}
	if strings.TrimSpace(dest) == "" {
		return errors.New("destination is required")
	}
	target := filepath.Join(dest, collection)
	if err := rejectDestinationInsideRoot(root, target); err != nil {
		return err
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := copyDir(filepath.Join(root, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func Export(root, dest string) error {
	root, err := requireSkillsRoot(root)
	if err != nil {
		return err
	}
	if strings.TrimSpace(dest) == "" {
		return errors.New("destination is required")
	}
	if err := rejectDestinationInsideRoot(root, dest); err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := copyDir(filepath.Join(root, entry.Name()), filepath.Join(dest, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func cleanCollectionName(collection string) (string, error) {
	collection = strings.TrimSpace(collection)
	if collection == "" {
		return "", errors.New("skill collection is required")
	}
	if collection == "." || collection == ".." || filepath.Base(collection) != collection || strings.ContainsAny(collection, `/\`) {
		return "", fmt.Errorf("invalid skill collection %q", collection)
	}
	return collection, nil
}

func rejectDestinationInsideRoot(root, dest string) error {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	destAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootAbs, destAbs)
	if err != nil {
		return err
	}
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))) {
		return errors.New("destination must not be the source or a subdirectory of it")
	}
	return nil
}

func requireSkillsRoot(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("skills root is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skills root is not a directory: %s", abs)
	}
	collections, err := os.ReadDir(abs)
	if err != nil {
		return "", err
	}
	for _, collection := range collections {
		if !collection.IsDir() {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(abs, collection.Name(), "*", "SKILL.md"))
		if err != nil {
			return "", err
		}
		if len(matches) > 0 {
			return abs, nil
		}
	}
	return "", fmt.Errorf("skills root has no installed skill collections: %s", abs)
}

func requireSkillCollectionRoot(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("skill collection root is empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("skill collection root is not a directory: %s", abs)
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if info, err := os.Stat(filepath.Join(abs, entry.Name(), "SKILL.md")); err == nil && !info.IsDir() {
			return abs, nil
		}
	}
	return "", fmt.Errorf("skill collection root contains no skills: %s", abs)
}

func readFrontmatter(path string) (frontmatter, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return frontmatter{}, err
	}
	text := string(raw)
	if !strings.HasPrefix(text, "---\n") {
		return frontmatter{}, fmt.Errorf("%s: missing frontmatter", path)
	}
	end := strings.Index(text[len("---\n"):], "\n---")
	if end < 0 {
		return frontmatter{}, fmt.Errorf("%s: missing frontmatter terminator", path)
	}
	block := text[len("---\n") : len("---\n")+end]
	fm := frontmatter{}
	for _, line := range strings.Split(block, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			fm.Name = strings.Trim(strings.TrimSpace(val), `"'`)
		case "description":
			fm.Description = strings.Trim(strings.TrimSpace(val), `"'`)
		}
	}
	if fm.Name == "" {
		return frontmatter{}, fmt.Errorf("%s: frontmatter missing name", path)
	}
	if fm.Description == "" {
		return frontmatter{}, fmt.Errorf("%s: frontmatter missing description", path)
	}
	return fm, nil
}

func copyDir(src, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		destPath := filepath.Join(dest, entry.Name())
		if entry.IsDir() {
			if err := copyDir(srcPath, destPath); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(srcPath, destPath); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}
