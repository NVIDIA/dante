// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package site_secrets

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"text/template/parse"

	local_identity "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity"
	"gopkg.in/yaml.v3"
)

// DefaultSeedOverrides sets the value kinds of the DSX SBOM's store entries
// that a random password does not fit.
//
//go:embed seed-overrides.yaml
var DefaultSeedOverrides []byte

// storedEntry is one store entry that an operator object reads.
type storedEntry struct {
	Engine string
	Mount  string
	Path   string
	Fields []string
}

// templateFields returns the fields that a transformation's templates read:
// get .Secrets "x", index .Secrets "x" and .Secrets.x. It fails on a
// template that does not parse, or that reads .Secrets in any other way,
// whose fields it cannot name.
func templateFields(transform map[string]any) ([]string, error) {
	var fields []string
	for name, value := range child(transform, "templates") {
		entry, _ := value.(map[string]any)
		// The operator's template functions are not known here: check the syntax only.
		tree := parse.New(name)
		tree.Mode = parse.SkipFuncCheck
		// The tree set receives the main template and each {{ define }}: every one is read.
		trees := map[string]*parse.Tree{}
		if _, err := tree.Parse(text(entry, "text"), "{{", "}}", trees); err != nil {
			return nil, fmt.Errorf("transformation template %s does not parse: %s", name, firstLine(err.Error()))
		}
		for _, defined := range trees {
			if defined.Root == nil {
				continue
			}
			found, err := secretsFields(defined.Root)
			if err != nil {
				return nil, fmt.Errorf("transformation template %s: %w", name, err)
			}
			fields = append(fields, found...)
		}
	}
	return fields, nil
}

// secretsFields walks a parsed template and returns the .Secrets fields it reads.
func secretsFields(node parse.Node) ([]string, error) {
	var fields []string
	var walk func(parse.Node) error
	walk = func(node parse.Node) error {
		switch n := node.(type) {
		case *parse.ListNode:
			if n == nil {
				return nil
			}
			for _, child := range n.Nodes {
				if err := walk(child); err != nil {
					return err
				}
			}
		case *parse.ActionNode:
			return walk(n.Pipe)
		case *parse.PipeNode:
			if n == nil {
				return nil
			}
			for _, cmd := range n.Cmds {
				if err := walk(cmd); err != nil {
					return err
				}
			}
		case *parse.IfNode:
			return walkBranch(walk, &n.BranchNode)
		case *parse.RangeNode:
			return walkBranch(walk, &n.BranchNode)
		case *parse.WithNode:
			return walkBranch(walk, &n.BranchNode)
		case *parse.TemplateNode:
			return walk(n.Pipe)
		case *parse.CommandNode:
			for i, arg := range n.Args {
				// .Secrets... is a field node; $.Secrets... is the root variable's.
				var ident []string
				switch a := arg.(type) {
				case *parse.FieldNode:
					ident = a.Ident
				case *parse.VariableNode:
					if len(a.Ident) > 1 && a.Ident[0] == "$" {
						ident = a.Ident[1:]
					}
				}
				if len(ident) == 0 || ident[0] != "Secrets" {
					if err := walk(arg); err != nil {
						return err
					}
					continue
				}
				switch {
				case len(ident) == 2:
					fields = append(fields, ident[1])
				case len(ident) == 1 && i == 1 && len(n.Args) > 2 && isGetOrIndex(n.Args[0]):
					key, ok := n.Args[2].(*parse.StringNode)
					if !ok {
						return fmt.Errorf("%s reads a .Secrets field whose name is not a literal string", n)
					}
					fields = append(fields, key.Text)
				default:
					return fmt.Errorf("%s reads .Secrets in a way the seed plan cannot follow", n)
				}
			}
		}
		return nil
	}
	err := walk(node)
	return fields, err
}

func walkBranch(walk func(parse.Node) error, b *parse.BranchNode) error {
	for _, node := range []parse.Node{b.Pipe, b.List, b.ElseList} {
		if list, ok := node.(*parse.ListNode); ok && list == nil {
			continue
		}
		if err := walk(node); err != nil {
			return err
		}
	}
	return nil
}

func isGetOrIndex(node parse.Node) bool {
	id, ok := node.(*parse.IdentifierNode)
	return ok && (id.Ident == "get" || id.Ident == "index")
}

// ParseSeedOverrides reads an override file: a seed plan whose entries may
// hold one "*" in mount/path. Each "{*}" in a value kind becomes the text that
// the "*" matched.
func ParseSeedOverrides(data []byte) (local_identity.SeedPlan, error) {
	var overrides local_identity.SeedPlan
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&overrides); err != nil && !errors.Is(err, io.EOF) {
		return overrides, fmt.Errorf("seed overrides are not valid: %w", err)
	}
	var more any
	if err := decoder.Decode(&more); !errors.Is(err, io.EOF) {
		return overrides, fmt.Errorf("seed overrides hold more than one YAML document")
	}
	for i, rule := range overrides.Secrets {
		if strings.Count(rule.Mount+"/"+rule.Path, "*") > 1 || len(rule.Fields) == 0 {
			return overrides, fmt.Errorf("seed override %d (%s/%s) needs fields and at most one *", i, rule.Mount, rule.Path)
		}
		if rule.Type != "" && rule.Type != "kv-v1" && rule.Type != "kv-v2" {
			return overrides, fmt.Errorf("seed override %d (%s/%s): type must be kv-v1 or kv-v2", i, rule.Mount, rule.Path)
		}
		// The rule's own mount and path, with "*" standing for one name.
		probe := local_identity.SeedPlan{Secrets: []local_identity.SeedSecret{{Type: "kv-v2", Mount: strings.ReplaceAll(rule.Mount, "*", "x"),
			Path: strings.ReplaceAll(rule.Path, "*", "x"), Fields: map[string]string{}}}}
		for field, kind := range rule.Fields {
			probe.Secrets[0].Fields[field] = strings.ReplaceAll(kind, "{*}", "x")
		}
		if err := probe.Validate(); err != nil {
			return overrides, fmt.Errorf("seed override %d (%s/%s): %w", i, rule.Mount, rule.Path, err)
		}
	}
	return overrides, nil
}

// entryKey identifies a store entry by its mount and its path, which can
// both hold slashes.
func entryKey(mount, path string) string { return mount + "\x00" + path }

// matchEntry reports whether an override names the entry at mount and path,
// and what its "*" (in the mount or in the path) matched.
func matchEntry(rule local_identity.SeedSecret, mount, path string) (string, bool) {
	if strings.Contains(rule.Mount, "*") {
		text, ok := match(rule.Mount, mount)
		return text, ok && rule.Path == path
	}
	text, ok := match(rule.Path, path)
	return text, ok && rule.Mount == mount
}

// match reports whether name fits pattern (at most one "*") and what the "*" matched.
func match(pattern, name string) (string, bool) {
	prefix, suffix, glob := strings.Cut(pattern, "*")
	if !glob {
		return "", pattern == name
	}
	if len(name) < len(prefix)+len(suffix)+1 || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return "", false
	}
	return name[len(prefix) : len(name)-len(suffix)], true
}

// SeedPlan lists the store entries that the rendered cluster's operator
// objects read, as a seed plan for deploy-local-identity. Each field that a
// transformation template reads gets random_password, unless the most
// specific override that matches the entry sets its kind. A dynamic secret's
// entry is listed only when an override matches it. An override without "*"
// that matches no entry adds its entry. In dry-run it returns an empty plan
// without reading the host.
func (c Client) SeedPlan(ctx context.Context, r Render, overrides local_identity.SeedPlan) (local_identity.SeedPlan, error) {
	var plan local_identity.SeedPlan
	if err := r.Validate(); err != nil || c.DryRun {
		return plan, err
	}
	if err := c.connected(); err != nil {
		return plan, err
	}
	render, err := r.planner(c.host, c.helm).plan(ctx)
	if err != nil {
		return plan, err
	}
	entries := map[string]*local_identity.SeedSecret{}
	dynamic := map[string]bool{}
	engines := map[string]string{}
	for _, stored := range render.Stored {
		key := entryKey(stored.Mount, stored.Path)
		// One entry has one type: objects that read it as different types cannot all be served.
		if engine, seen := engines[key]; seen && engine != stored.Engine {
			return plan, fmt.Errorf("the render reads the store entry %s/%s as both %s and %s", stored.Mount, stored.Path, engine, stored.Engine)
		}
		engines[key] = stored.Engine
		entry := entries[key]
		if entry == nil {
			kvType := stored.Engine
			if kvType == "dynamic" {
				kvType, dynamic[key] = "kv-v1", true
			}
			entry = &local_identity.SeedSecret{Type: kvType, Mount: stored.Mount, Path: stored.Path, Fields: map[string]string{}}
			entries[key] = entry
		}
		for _, field := range stored.Fields {
			entry.Fields[field] = "random_password"
		}
	}
	// Each entry takes the fields of the most specific override that matches it:
	// the longest pattern, an exact one before a "*" one, the later one on a tie.
	overridden := map[string]bool{}
	for key, entry := range entries {
		best, bestScore, captured := -1, -1, ""
		for i, rule := range overrides.Secrets {
			pattern := rule.Mount + "/" + rule.Path
			if text, ok := matchEntry(rule, entry.Mount, entry.Path); ok {
				score := 2 * len(pattern)
				if !strings.Contains(pattern, "*") {
					score++
				}
				if score >= bestScore {
					best, bestScore, captured = i, score, text
				}
			}
		}
		if best < 0 {
			continue
		}
		rule := overrides.Secrets[best]
		overridden[key] = true
		// A static secret's object names the entry's KV version; an override may set it only for a dynamic one.
		if rule.Type != "" && !dynamic[key] && rule.Type != entry.Type {
			return plan, fmt.Errorf("the seed override for %s/%s sets type %s, but the render reads the entry as %s", entry.Mount, entry.Path, rule.Type, entry.Type)
		}
		if rule.Type != "" {
			entry.Type = rule.Type
		}
		for field, kind := range rule.Fields {
			entry.Fields[field] = strings.ReplaceAll(kind, "{*}", captured)
		}
	}
	// An exact override that the render does not read adds its entry, by default in KV v2; a later one wins.
	rendered := map[string]bool{}
	for key := range entries {
		rendered[key] = true
	}
	for _, rule := range overrides.Secrets {
		key := entryKey(rule.Mount, rule.Path)
		if rendered[key] || strings.Contains(rule.Mount+rule.Path, "*") {
			continue
		}
		added := rule
		if added.Type == "" {
			added.Type = "kv-v2"
		}
		entries[key], overridden[key] = &added, true
	}
	var missing []string
	for _, key := range entryKeys(entries) {
		entry := entries[key]
		if dynamic[key] && !overridden[key] {
			continue
		}
		if len(entry.Fields) == 0 {
			missing = append(missing, entry.Mount+"/"+entry.Path)
			continue
		}
		plan.Secrets = append(plan.Secrets, *entry)
	}
	// An object whose store entry the render does not name fails the plan: its entry would be missing.
	if len(render.Unresolved) > 0 {
		ref := render.Unresolved[0]
		return plan, fmt.Errorf("%s %s/%s in Application %s reads a store entry that the render does not name: %s", ref.Kind, ref.Namespace, ref.Name, ref.Application, ref.Reason)
	}
	// Charts from Helm repositories are not in the render: an override adds the entries they read.
	// Any other source that could not be read fails the plan.
	for _, source := range render.NotInspected {
		if source.Reason != reasonRemoteChart {
			return plan, fmt.Errorf("source %[2]s of Application %[1]s could not be read for the seed plan: %[3]s", source.Application, source.Source, source.Reason)
		}
		plan.Review = append(plan.Review, "not inspected: "+source.Application+" "+source.Source+": "+source.Reason)
	}
	if len(missing) > 0 {
		return plan, fmt.Errorf("the render reads %d store entr(ies) whose fields it does not name; list their fields in the seed overrides: %s", len(missing), strings.Join(missing, ", "))
	}
	return plan, plan.Validate()
}

func entryKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
