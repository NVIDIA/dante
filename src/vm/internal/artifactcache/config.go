// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package artifactcache defines input-addressed registry locations for build outputs.
package artifactcache

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/google/go-containerregistry/pkg/name"
)

type Config struct {
	Repository string
	Publish    bool
}

var repositoryPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(?::[0-9]+)?(?:/[a-z0-9]+(?:[._-]+[a-z0-9]+)*)+$`)
var kindPattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (c Config) Enabled() bool { return c.Repository != "" }

func (c Config) Validate() error {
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
	return name.NewTag(c.Repository+"/vmctl-"+kind+":inputs-"+key, name.StrictValidation)
}
