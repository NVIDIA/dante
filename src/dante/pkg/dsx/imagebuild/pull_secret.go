// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package imagebuild

import (
	"fmt"
	"strings"

	buildtypes "github.com/nvidia/dante/src/dante/pkg/dsx/imagebuild/types"
)

const cachePullSecret = "dante-dsx-registry"

// Deployment preparation owns this Secret. Build-only publication never calls
// this helper, and explicitly selected Secrets remain caller-managed. Selection
// has no side effects: the returned reconciliation runs only after images have
// been prepared successfully, so a failed login cannot replace a working key.
func preparePullSecret(client target, options buildtypes.Options, components []Component, namespaces []string) (buildtypes.Options, func() error, error) {
	if options.PullSecret != "" || !options.ImageRegistry.Enabled() || strings.TrimSpace(options.ImageRegistry.NGCAPIKey) == "" {
		return options, nil, nil
	}
	usesNVCR := false
	for _, component := range components {
		key := "mono-" + component.Name
		if component.Name == "auth-callout" {
			key = component.Name
		}
		reference, err := options.ImageRegistry.Resolve(key, key, sourceTag(options.GitRef))
		if err != nil {
			return options, nil, err
		}
		usesNVCR = usesNVCR || strings.HasPrefix(reference, "nvcr.io/")
	}
	if !usesNVCR {
		return options, nil, nil
	}
	if len(namespaces) == 0 {
		return options, nil, fmt.Errorf("cannot select the deployment namespace for the cached image pull Secret")
	}
	secrets, ok := client.(interface {
		EnsureImagePullSecret(namespace, name, apiKey string) error
	})
	if !ok {
		return options, nil, fmt.Errorf("deployment client cannot prepare the cached image pull Secret")
	}
	options.PullSecret = cachePullSecret
	for _, component := range components {
		upstream := "ngc-launchlayer-vmaas-dev-registry-creds"
		if component.Name == "auth-callout" {
			upstream = "ngc-dsx-registry-creds"
		}
		found := false
		for _, existing := range options.AdditionalPullSecrets {
			found = found || existing == upstream
		}
		if !found {
			options.AdditionalPullSecrets = append(options.AdditionalPullSecrets, upstream)
		}
	}
	reconcile := func() error {
		for _, namespace := range namespaces {
			if err := secrets.EnsureImagePullSecret(namespace, cachePullSecret, options.ImageRegistry.NGCAPIKey); err != nil {
				return fmt.Errorf("prepare cached image pull Secret in %s: %w", namespace, err)
			}
		}
		return nil
	}
	return options, reconcile, nil
}

func pullSecretValues(options buildtypes.Options) []map[string]string {
	values := []map[string]string{{"name": options.PullSecret}}
	seen := map[string]bool{options.PullSecret: true}
	for _, name := range options.AdditionalPullSecrets {
		if name != "" && !seen[name] {
			values = append(values, map[string]string{"name": name})
			seen[name] = true
		}
	}
	return values
}

func launchLayerNamespaces(components []Component) []string {
	var namespaces []string
	for _, group := range []struct {
		components []Component
		namespace  string
	}{{DH, "launchlayer-dh"}, {CSC, "launchlayer-csc"}} {
		selected := false
		for _, component := range components {
			for _, known := range group.components {
				selected = selected || component.Name == known.Name
			}
		}
		if selected {
			namespaces = append(namespaces, group.namespace)
		}
	}
	return namespaces
}
