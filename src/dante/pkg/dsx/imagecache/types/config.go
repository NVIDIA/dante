// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package types defines registry selection shared by DSX image producers.
package types

import (
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config selects reusable images independently of a deployment's local registry.
// Empty configuration preserves the task's original image behavior.
type Config struct {
	DPFCNISource             string               `yaml:"dpf_cni_source,omitempty" helptext:"OVS CNI provenance: empty inherits; vendor uses the original ARM image, public-v26.4.0 selects the pinned public source build for both architectures"`
	ArtifactPublish          *bool                `yaml:"artifact_publish,omitempty" default:"" helptext:"Publish newly built vmctl artifacts; unset inherits the workflow, whose default is false"`
	ArtifactPublishInherited *bool                `yaml:"-" json:"-" envconfig:"-" ignored:"true" default:"false"`
	ArtifactTag              string               `yaml:"artifact_tag,omitempty" helptext:"Optional published bundle tag for read-only vmctl artifact lookup; empty inherits the workflow and then uses canonical input-addressed artifacts"`
	Repository               string               `yaml:"repository" helptext:"Base registry and namespace; empty inherits the workflow image_registry.repository"`
	Tag                      string               `yaml:"tag" helptext:"Optional common image tag; empty preserves each image's existing tag, then defaults to 0.0.1"`
	Images                   map[string]Reference `yaml:"images" helptext:"Per-image repository, path and tag overrides keyed by the image catalog name"`
	VMImages                 map[string]string    `yaml:"vm_images,omitempty" helptext:"Complete five-image ARM64 stock-BFB or six-image repository VM catalog, mapped to immutable OCI repository@sha256 references; must match the selected provisioning mode"`
	NGCAPIKey                string               `yaml:"-" json:"-" ignored:"true" secret:"true"`
}

// InitializeDefaults preserves the distinction between an explicit false and
// the read-only default when nested task registries inherit workflow settings.
func (c *Config) InitializeDefaults() {
	if c.ArtifactPublish == nil {
		publish, inherited := false, true
		c.ArtifactPublish, c.ArtifactPublishInherited = &publish, &inherited
	} else if c.ArtifactPublishInherited == nil {
		inherited := false
		c.ArtifactPublishInherited = &inherited
	}
}

func (c *Config) UnmarshalYAML(node *yaml.Node) error {
	type plain Config
	decoded := plain(*c)
	if c.ArtifactPublish != nil {
		value := *c.ArtifactPublish
		decoded.ArtifactPublish = &value
	}
	if c.Images != nil {
		decoded.Images = make(map[string]Reference, len(c.Images))
		for key, value := range c.Images {
			decoded.Images[key] = value
		}
	}
	if c.VMImages != nil {
		decoded.VMImages = make(map[string]string, len(c.VMImages))
		for key, value := range c.VMImages {
			decoded.VMImages[key] = value
		}
	}
	if err := node.Decode(&decoded); err != nil {
		return err
	}
	var choice struct {
		Publish *bool `yaml:"artifact_publish"`
	}
	if err := node.Decode(&choice); err != nil {
		return err
	}
	*c = Config(decoded)
	if choice.Publish != nil {
		inherited := false
		c.ArtifactPublishInherited = &inherited
	}
	return nil
}

func (c Config) MarshalYAML() (any, error) {
	type plain Config
	value := plain(c)
	if c.ArtifactPublishInherited != nil && *c.ArtifactPublishInherited {
		value.ArtifactPublish = nil
	}
	return value, nil
}

type Reference struct {
	Repository string `yaml:"repository" helptext:"Optional base registry override for this image"`
	Path       string `yaml:"path" helptext:"Image repository path relative to the base repository"`
	Tag        string `yaml:"tag" helptext:"Image tag; empty inherits the task tag or the image's known version"`
}

var (
	repositoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*$`)
	pathPattern       = regexp.MustCompile(`^[a-z0-9]+(?:[._-]+[a-z0-9]+)*(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)*$`)
	tagPattern        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
)

// WithDefaults returns an independent merged configuration. Explicit task and
// per-image fields take precedence over workflow defaults.
func (c Config) WithDefaults(global Config) Config {
	if c.DPFCNISource == "" {
		c.DPFCNISource = global.DPFCNISource
	}
	if c.ArtifactTag == "" {
		c.ArtifactTag = global.ArtifactTag
	}
	if (c.ArtifactPublish == nil || (c.ArtifactPublishInherited != nil && *c.ArtifactPublishInherited)) && global.ArtifactPublish != nil {
		publish := *global.ArtifactPublish
		c.ArtifactPublish = &publish
		if global.ArtifactPublishInherited != nil {
			inherited := *global.ArtifactPublishInherited
			c.ArtifactPublishInherited = &inherited
		}
	}
	if c.NGCAPIKey == "" {
		c.NGCAPIKey = global.NGCAPIKey
	}
	if c.Repository == "" {
		c.Repository = global.Repository
	}
	if c.Tag == "" {
		c.Tag = global.Tag
	}
	merged := make(map[string]Reference, len(global.Images)+len(c.Images))
	for k, v := range global.Images {
		merged[k] = v
	}
	for k, v := range c.Images {
		old := merged[k]
		if v.Repository == "" {
			v.Repository = old.Repository
		}
		if v.Path == "" {
			v.Path = old.Path
		}
		if v.Tag == "" {
			v.Tag = old.Tag
		}
		merged[k] = v
	}
	c.Images = merged
	vmImages := make(map[string]string, len(global.VMImages)+len(c.VMImages))
	for key, value := range global.VMImages {
		vmImages[key] = value
	}
	for key, value := range c.VMImages {
		vmImages[key] = value
	}
	c.VMImages = vmImages
	return c
}

func (c Config) Enabled() bool {
	return c.Repository != "" || len(c.Images) != 0 || len(c.VMImages) != 0
}

// UsesNVCR identifies whether the selected repositories can use an NGC key.
// NGC credentials must never be sent to a different registry hostname.
func (c Config) UsesNVCR() bool {
	uses := func(repository string) bool {
		return repository == "nvcr.io" || strings.HasPrefix(repository, "nvcr.io/")
	}
	if uses(c.Repository) {
		return true
	}
	for _, image := range c.Images {
		if uses(image.Repository) {
			return true
		}
	}
	return false
}

// Resolve creates a complete Docker reference. A version already known by the
// caller is retained unless explicitly overridden; unversioned images use 0.0.1.
func (c Config) Resolve(key, defaultPath, defaultTag string) (string, error) {
	r := c.Images[key]
	if r.Repository == "" {
		r.Repository = c.Repository
	}
	if r.Path == "" {
		r.Path = defaultPath
		if r.Path == "" {
			r.Path = key
		}
	}
	if r.Tag == "" {
		r.Tag = c.Tag
	}
	if r.Tag == "" {
		r.Tag = defaultTag
	}
	if r.Tag == "" {
		r.Tag = "0.0.1"
	}
	r.Repository = strings.TrimRight(r.Repository, "/")
	if !repositoryPattern.MatchString(r.Repository) || !pathPattern.MatchString(r.Path) || !tagPattern.MatchString(r.Tag) {
		return "", fmt.Errorf("image %q requires a registry/namespace, relative image path, and valid tag without credentials or a URL scheme", key)
	}
	// NVCR supports org/image or org/team/image, not arbitrary subdirectories.
	if strings.HasPrefix(r.Repository, "nvcr.io/") && strings.Count(r.Repository+"/"+r.Path, "/") > 3 {
		return "", fmt.Errorf("image %q exceeds NVCR's org/team/image path depth; use a flat image name such as %s", key, key)
	}
	return r.Repository + "/" + r.Path + ":" + r.Tag, nil
}

// NativeDPFCNI selects the same source recipe for publication and consumers.
func (c Config) NativeDPFCNI() (bool, error) {
	switch c.DPFCNISource {
	case "", "vendor":
		return false, nil
	case "public-v26.4.0":
		return true, nil
	default:
		return false, fmt.Errorf("image_registry.dpf_cni_source must be vendor or public-v26.4.0, got %q", c.DPFCNISource)
	}
}
