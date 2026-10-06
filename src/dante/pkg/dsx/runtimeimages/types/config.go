// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package types

import (
	"fmt"
	"regexp"
	"strings"
)

// Config selects exact runtime image replacements independently of chart locations.
type Config struct {
	Images         map[string]string `yaml:"images" json:"images" helptext:"Exact source image to destination image mappings; unlisted references remain unchanged"`
	PullSecretName string            `yaml:"pull_secret_name" json:"pull_secret_name" helptext:"Existing registry pull secret in each affected namespace; credentials are never stored in this mapping"`
	Architecture   string            `yaml:"architecture" json:"architecture" helptext:"Required target cluster architecture, arm64 or amd64, for the selected image manifests"`
}

func (c Config) Enabled() bool { return len(c.Images) != 0 }

func (c Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if c.Architecture != "arm64" && c.Architecture != "amd64" {
		return fmt.Errorf("runtime_images.architecture must be arm64 or amd64")
	}
	if len(c.PullSecretName) > 63 || !regexp.MustCompile(`^[a-z0-9](?:[-a-z0-9]*[a-z0-9])?$`).MatchString(c.PullSecretName) {
		return fmt.Errorf("runtime_images.pull_secret_name must name an existing Kubernetes Secret")
	}
	for source, destination := range c.Images {
		for _, image := range []string{source, destination} {
			if strings.TrimSpace(image) != image || image == "" || strings.ContainsAny(image, "\x00\r\n\t '\"\\") || strings.Contains(image, "://") {
				return fmt.Errorf("runtime_images requires unambiguous container image references")
			}
		}
		if !strings.Contains(destination, "/") || (!strings.Contains(destination, "@sha256:") && !strings.Contains(destination[strings.LastIndex(destination, "/")+1:], ":")) {
			return fmt.Errorf("runtime_images destinations require a registry/repository and explicit tag or digest")
		}
	}
	return nil
}
