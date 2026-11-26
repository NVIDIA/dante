// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines shared Helm chart registry selection.
package types

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Repository        string               `yaml:"repository" json:"repository,omitempty" helptext:"OCI registry and namespace for reusable Helm charts; empty inherits global.chart_registry"`
	Version           string               `yaml:"version" json:"version,omitempty" helptext:"Optional common chart version override; otherwise retain each chart's version"`
	Enabled           *bool                `yaml:"enabled,omitempty" json:"enabled,omitempty" default:"" helptext:"Prefer published charts; false uses the original chart sources; unset inherits the workflow"`
	EnabledInherited  *bool                `yaml:"-" json:"-" envconfig:"-" ignored:"true" default:"false"`
	Charts            map[string]Reference `yaml:"charts" json:"charts,omitempty" helptext:"Per-chart repository, path, version and enablement overrides, keyed by original chart name"`
	NGCAPIKey         string               `yaml:"-" json:"-" ignored:"true" secret:"true"`
	SourceCredentials map[string]string    `yaml:"-" json:"-" ignored:"true" secret:"true"`
	SkipReferences    []string             `yaml:"-" json:"skip_references,omitempty" ignored:"true"`
}

type Reference struct {
	Repository       string `yaml:"repository" json:"repository,omitempty" helptext:"Optional OCI repository override for this chart"`
	Path             string `yaml:"path" json:"path,omitempty" helptext:"Chart path relative to the repository; its basename must match the packaged chart name"`
	Version          string `yaml:"version" json:"version,omitempty" helptext:"Pinned chart version; empty retains the selected chart's version"`
	Enabled          *bool  `yaml:"enabled,omitempty" json:"enabled,omitempty" default:"" helptext:"False bypasses the chart registry for this chart; unset inherits the workflow"`
	EnabledInherited *bool  `yaml:"-" json:"-" envconfig:"-" ignored:"true" default:"false"`
}

// InitializeDefaults runs after YAML and environment settings are merged. The
// marker distinguishes an initialized pointer from an explicit user choice.
func (c *Config) InitializeDefaults() {
	initializeEnabled(&c.Enabled, &c.EnabledInherited)
	for name, ref := range c.Charts {
		initializeEnabled(&ref.Enabled, &ref.EnabledInherited)
		c.Charts[name] = ref
	}
}

func initializeEnabled(enabled, inherited **bool) {
	if *enabled == nil {
		on, unset := true, true
		*enabled, *inherited = &on, &unset
	} else if *inherited == nil {
		explicit := false
		*inherited = &explicit
	}
}

func inheritsEnabled(enabled, inherited *bool) bool {
	return enabled == nil || (inherited != nil && *inherited)
}

// UnmarshalYAML retains inheritance when an invocation overrides only another
// setting, but makes an explicit enabled override authoritative.
func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	type plain Config
	decoded := plain(*c)
	if c.Enabled != nil {
		enabled := *c.Enabled
		decoded.Enabled = &enabled
	}
	if c.Charts != nil {
		decoded.Charts = make(map[string]Reference, len(c.Charts))
		for name, ref := range c.Charts {
			decoded.Charts[name] = ref
		}
	}
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	// YAML map values normally replace entire structs. Invocation overrides
	// instead retain a chart's existing selections for omitted fields.
	var overrides struct {
		Charts map[string]yaml.Node `yaml:"charts"`
	}
	if err := node.Decode(&overrides); err != nil {
		return err
	}
	for name, override := range overrides.Charts {
		if ref, ok := c.Charts[name]; ok && override.Tag != "!!null" {
			if err := override.Decode(&ref); err != nil {
				return err
			}
			decoded.Charts[name] = ref
		}
	}
	*c = Config(decoded)
	resetEnabledInheritance(node, &c.EnabledInherited)
	return nil
}

func (r *Reference) UnmarshalYAML(node *yaml.Node) error {
	type plain Reference
	decoded := plain(*r)
	if r.Enabled != nil {
		enabled := *r.Enabled
		decoded.Enabled = &enabled
	}
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	*r = Reference(decoded)
	resetEnabledInheritance(node, &r.EnabledInherited)
	return nil
}

func resetEnabledInheritance(node *yaml.Node, inherited **bool) {
	// Decode the choice separately so YAML aliases and merged mappings have the
	// same explicit-choice semantics as a direct enabled key.
	var choice struct {
		Enabled *bool `yaml:"enabled"`
	}
	if err := node.Decode(&choice); err == nil && choice.Enabled != nil {
		explicit := false
		*inherited = &explicit
		return
	}
	if node.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == "enabled" {
			unset := node.Content[i+1].Tag == "!!null"
			*inherited = &unset
		}
	}
}

// MarshalYAML preserves unset choices when a resolved workflow is rendered and
// subsequently loaded. JSON still carries effective values for Helm helpers.
func (c Config) MarshalYAML() (any, error) {
	type plain Config
	if inheritsEnabled(c.Enabled, c.EnabledInherited) {
		c.Enabled = nil
	}
	return plain(c), nil
}

func (r Reference) MarshalYAML() (any, error) {
	type plain Reference
	if inheritsEnabled(r.Enabled, r.EnabledInherited) {
		r.Enabled = nil
	}
	return plain(r), nil
}

var (
	repositoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+$`)
	pathPattern       = regexp.MustCompile(`^[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*$`)
	versionPattern    = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)
)

func (c Config) IsEnabled() bool {
	return (c.Enabled == nil || *c.Enabled) && (c.Repository != "" || len(c.Charts) != 0)
}

func (c Config) WithDefaults(global Config) Config {
	if c.Repository == "" {
		c.Repository = global.Repository
	}
	if c.Version == "" {
		c.Version = global.Version
	}
	if inheritsEnabled(c.Enabled, c.EnabledInherited) {
		c.Enabled = global.Enabled
		c.EnabledInherited = global.EnabledInherited
	}
	if c.NGCAPIKey == "" {
		c.NGCAPIKey = global.NGCAPIKey
	}
	credentials := make(map[string]string, len(global.SourceCredentials)+len(c.SourceCredentials))
	for name, key := range global.SourceCredentials {
		credentials[name] = key
	}
	for name, key := range c.SourceCredentials {
		credentials[name] = key
	}
	c.SourceCredentials = credentials
	charts := make(map[string]Reference, len(global.Charts)+len(c.Charts))
	for name, ref := range global.Charts {
		charts[name] = ref
	}
	for name, ref := range c.Charts {
		old := charts[name]
		if ref.Repository == "" {
			ref.Repository = old.Repository
		}
		if ref.Path == "" {
			ref.Path = old.Path
		}
		if ref.Version == "" {
			ref.Version = old.Version
		}
		if inheritsEnabled(ref.Enabled, ref.EnabledInherited) {
			ref.Enabled = old.Enabled
			ref.EnabledInherited = old.EnabledInherited
		}
		charts[name] = ref
	}
	c.Charts = charts
	c.SkipReferences = append(append([]string{}, global.SkipReferences...), c.SkipReferences...)
	c.InitializeDefaults()
	return c
}

func (c Config) WithoutReferences(refs ...string) Config {
	c.SkipReferences = append(append([]string{}, c.SkipReferences...), refs...)
	return c
}

func (c Config) UsesNVCR() bool {
	uses := func(repo string) bool { return strings.HasPrefix(strings.TrimPrefix(repo, "oci://"), "nvcr.io/") }
	if uses(c.Repository) {
		return true
	}
	for _, ref := range c.Charts {
		if uses(ref.Repository) {
			return true
		}
	}
	return false
}

// Resolve returns an OCI reference and pinned chart version. A disabled chart
// returns empty strings, preserving its original source without registry IO.
func (c Config) Resolve(name, version string) (string, string, error) {
	ref := c.Charts[name]
	if !c.IsEnabled() || (ref.Enabled != nil && !*ref.Enabled) {
		return "", "", nil
	}
	if ref.Repository == "" {
		ref.Repository = c.Repository
	}
	if ref.Repository == "" {
		return "", "", nil
	}
	if ref.Path == "" {
		ref.Path = name
	}
	if ref.Version != "" {
		version = ref.Version
	} else if c.Version != "" {
		version = c.Version
	}
	if version == "" {
		version = "0.0.1"
	}
	repo := strings.TrimSuffix(strings.TrimPrefix(ref.Repository, "oci://"), "/")
	if !repositoryPattern.MatchString(repo) || !pathPattern.MatchString(ref.Path) || !versionPattern.MatchString(version) {
		return "", "", fmt.Errorf("chart %q requires an OCI registry/namespace, relative chart path and semantic version", name)
	}
	if strings.HasPrefix(repo, "nvcr.io/") && strings.Count(repo+"/"+ref.Path, "/") > 3 {
		return "", "", fmt.Errorf("chart %q exceeds NVCR's org/team/chart path depth", name)
	}
	return "oci://" + repo + "/" + ref.Path, version, nil
}

func (c Config) Validate() error {
	if strings.ContainsAny(c.NGCAPIKey, "\x00\r\n") {
		return fmt.Errorf("ngc.api_key must be a single-line key")
	}
	for repository, key := range c.SourceCredentials {
		if !strings.HasPrefix(repository, "https://helm.ngc.nvidia.com/") || strings.ContainsAny(key, "\x00\r\n") {
			return fmt.Errorf("upstream chart credentials require an exact NGC Helm repository URL and single-line key")
		}
		relative := strings.TrimSuffix(strings.TrimPrefix(repository, "https://helm.ngc.nvidia.com/"), "/")
		if !pathPattern.MatchString(relative) || strings.Count(relative, "/") != 1 {
			return fmt.Errorf("upstream chart credentials require an exact NGC organization/team repository")
		}
	}
	if !c.IsEnabled() {
		return nil
	}
	if c.Repository != "" {
		if _, _, err := c.Resolve("chart", "0.0.1"); err != nil {
			return err
		}
	}
	for name := range c.Charts {
		if _, _, err := c.Resolve(name, "0.0.1"); err != nil {
			return err
		}
	}
	return nil
}
