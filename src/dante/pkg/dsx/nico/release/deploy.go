// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package release

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	release_types "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	"github.com/nvidia/dante/src/dante/pkg/log"
)

// Defaults identifies the upstream chart and release boundary for a task.
type Defaults struct {
	Phase              string
	RelativeChart      string
	RelativeValues     string
	Release            string
	Namespace          string
	RequiredNamespaces []string
}

// ApplyBuildImageDefaults wires the image registry and tag published by
// build-nico-images into a downstream NICo chart unless that chart already has
// an explicit value override.
func ApplyBuildImageDefaults(values map[string]any, registry, tag string) map[string]any {
	if strings.TrimSpace(registry) == "" && strings.TrimSpace(tag) == "" {
		return values
	}
	if values == nil {
		values = map[string]any{}
	}
	if strings.TrimSpace(registry) != "" {
		if _, ok := values["global.image.repository"]; !ok {
			values["global.image.repository"] = strings.TrimSuffix(registry, "/")
		}
	}
	if strings.TrimSpace(tag) != "" {
		if _, ok := values["global.image.tag"]; !ok {
			values["global.image.tag"] = tag
		}
	}
	return values
}

// Deploy resolves task overrides and performs one install-or-upgrade.
func Deploy(client nico.Client, conf release_types.Config, sourcePath, configuredValues string, defaults Defaults) (release_types.Result, error) {
	return DeployWith(client, conf, sourcePath, configuredValues, defaults, client.DeployChart)
}

// DeployWith resolves common chart configuration and delegates installation to
// a component-specific client operation when extra preparation is required.
func DeployWith(client nico.Client, conf release_types.Config, sourcePath, configuredValues string, defaults Defaults, deploy func(nico.ChartRequest) (nico.PhaseResult, error)) (release_types.Result, error) {
	if sourcePath == "" {
		return release_types.Result{}, fmt.Errorf("%s requires source_path or configure-nico results", defaults.Phase)
	}
	manage := conf.Manage == nil || *conf.Manage
	chartPath := conf.ChartPath
	if chartPath == "" {
		chartPath = filepath.Join(sourcePath, filepath.FromSlash(defaults.RelativeChart))
	}
	valuesPath := conf.ValuesPath
	if valuesPath == "" {
		valuesPath = configuredValues
	}
	if valuesPath == "" && defaults.RelativeValues != "" {
		valuesPath = filepath.Join(sourcePath, filepath.FromSlash(defaults.RelativeValues))
	}
	release := conf.ReleaseName
	if release == "" {
		release = defaults.Release
	}
	namespace := conf.Namespace
	if namespace == "" {
		namespace = defaults.Namespace
	}
	if !manage {
		log.Notice("Reusing DSX-managed NICo release", "release", release, "namespace", namespace)
		return release_types.Result{Release: release, Namespace: namespace, ChartPath: chartPath, ValuesPath: valuesPath, Managed: false}, nil
	}
	wait := conf.Wait == nil || *conf.Wait
	waitJobs := conf.WaitJobs == nil || *conf.WaitJobs
	deployed, err := deploy(nico.ChartRequest{
		Name: release, ChartPath: chartPath, Namespace: namespace, Version: conf.Version,
		ValuesPath: valuesPath, Values: conf.Values, Wait: wait, WaitJobs: waitJobs,
		RequiredNamespaces: defaults.RequiredNamespaces, TimeoutSeconds: conf.TimeoutSeconds,
	})
	if err != nil {
		return release_types.Result{}, err
	}
	return release_types.Result{Release: deployed.Release, Namespace: deployed.Namespace, ChartPath: deployed.ChartPath, ValuesPath: deployed.ValuesPath, Managed: true}, nil
}
