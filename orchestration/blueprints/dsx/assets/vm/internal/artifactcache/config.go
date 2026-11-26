// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package artifactcache defines input-addressed registry locations for build outputs.
package artifactcache

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
)

type Config struct {
	Repository string
	Publish    bool
	Tag        string
}

var repositoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+$`)
var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var tagPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func (c Config) Enabled() bool { return c.Repository != "" }

func (c Config) Validate() error {
	if c.Tag != "" {
		if !tagPattern.MatchString(c.Tag) {
			return fmt.Errorf("artifact_tag must be a valid OCI tag of 1-128 ASCII characters")
		}
		if c.Publish {
			return fmt.Errorf("published artifact bundles are read-only; artifact_tag cannot be combined with artifact_publish")
		}
		if c.Repository == "" {
			return fmt.Errorf("artifact_tag requires artifact_registry")
		}
	}
	if c.Repository == "" {
		if c.Publish {
			return fmt.Errorf("artifact publication requires artifact_registry")
		}
		return nil
	}
	if !repositoryPattern.MatchString(c.Repository) {
		return fmt.Errorf("artifact_registry must be a registry and namespace without a scheme, tag, or digest")
	}
	_, err := name.NewRepository(c.Repository, name.StrictValidation)
	return err
}

// Reference keeps artifact families separate and never uses a mutable latest tag.
func (c Config) Reference(kind, key string) (name.Tag, error) {
	if err := c.Validate(); err != nil {
		return name.Tag{}, err
	}
	if !c.Enabled() {
		return name.Tag{}, fmt.Errorf("artifact registry is not configured")
	}
	key = strings.TrimPrefix(key, "sha256:")
	if !kindPattern.MatchString(kind) || !digestPattern.MatchString(key) {
		return name.Tag{}, fmt.Errorf("artifact reference requires a family and SHA-256 build input digest")
	}
	tag := "inputs-" + key
	if c.Tag != "" {
		original := tag
		tag += "-" + c.Tag
		if len(tag) > 128 {
			// Keep the publication contract in ci/dsx-publication/bundle-tags.py:
			// hash the compact JSON pair, retaining 128 bits of its identity.
			identity, err := json.Marshal([]string{original, c.Tag})
			if err != nil {
				return name.Tag{}, err
			}
			digest := sha256.Sum256(identity)
			tag = original[:min(len(original), 94)] + fmt.Sprintf("-b%x", digest[:16])
		}
	}
	return name.NewTag(c.Repository+"/vmctl-"+kind+":"+tag, name.StrictValidation)
}
