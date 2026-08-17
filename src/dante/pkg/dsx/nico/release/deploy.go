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
	Values             map[string]any
}

// BuildImageDefaults returns the lowest-precedence Helm values for images
// published by build-nico-images. Site values and inline task values are
// applied after these defaults by the NICo client.
func BuildImageDefaults(registry, tag string) map[string]any {
	values := map[string]any{}
	if strings.TrimSpace(registry) == "" && strings.TrimSpace(tag) == "" {
		return values
	}
	if strings.TrimSpace(registry) != "" {
		values["global.image.repository"] = strings.TrimSuffix(registry, "/")
	}
	if strings.TrimSpace(tag) != "" {
		values["global.image.tag"] = tag
	}
	return values
}

// CoreImageRepository resolves the complete Core image repository. The
// compatibility alias is preferred when build-nico-images published it.
func CoreImageRepository(registry string, images []string) string {
	registry = strings.TrimSuffix(strings.TrimSpace(registry), "/")
	if registry == "" {
		return ""
	}
	image := "nico"
	for _, candidate := range images {
		if candidate == "nvmetal-carbide" {
			image = candidate
			break
		}
	}
	return registry + "/" + image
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
		DefaultValues: defaults.Values, ValuesPath: valuesPath, Values: conf.Values, Wait: wait, WaitJobs: waitJobs,
		RequiredNamespaces: defaults.RequiredNamespaces, TimeoutSeconds: conf.TimeoutSeconds,
	})
	if err != nil {
		return release_types.Result{}, err
	}
	return release_types.Result{Release: deployed.Release, Namespace: deployed.Namespace, ChartPath: deployed.ChartPath, ValuesPath: deployed.ValuesPath, Managed: true}, nil
}
