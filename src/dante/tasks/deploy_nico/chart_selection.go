// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package deploy_nico

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	release "github.com/nvidia/dante/src/dante/pkg/dsx/nico/release/types"
	types "github.com/nvidia/dante/src/dante/tasks/deploy_nico/types"
)

type releaseChartSelection struct {
	stage, name, path string
	config            release.Config
}

func releaseChartSelections(conf types.Config) []releaseChartSelection {
	return []releaseChartSelection{
		{"deploy-nico-core", "nico", "helm", conf.DeployNicoCore.Config},
		{"deploy-nico-rest", "nico-rest", "helm/rest/nico-rest", conf.DeployNicoRest.Config},
		{"deploy-nico-flow", "nico-flow", nico.FlowChartPath, conf.DeployNicoFlow.Config},
		{"deploy-nico-site-agent", "nico-rest-site-agent", "helm/rest/nico-rest-site-agent", conf.DeployNicoSiteAgent.Config},
	}
}

func explicitChartEnabled(value, inherited *bool) bool {
	return value != nil && (inherited == nil || !*inherited)
}

func explicitChartReference(ref charttypes.Reference) charttypes.Reference {
	if !explicitChartEnabled(ref.Enabled, ref.EnabledInherited) {
		ref.Enabled = nil
	}
	ref.EnabledInherited = nil
	return ref
}

// Release charts are hydrated only while the worktree is pristine. Keep each
// release's explicit choices in that preparation policy, before site patches.
func prepareReleaseChartSelections(conf *types.Config, raw types.Config) error {
	prep := &conf.PrepareNicoLabConfig
	prep.RequiredChartSelection = ""
	selected := map[string]charttypes.Reference{}
	owners := map[string]string{}
	requiresPreparation := false
	put := func(name string, ref charttypes.Reference, stage string) error {
		ref = explicitChartReference(ref)
		if ref == (charttypes.Reference{}) {
			return nil
		}
		if previous, exists := selected[name]; exists && !reflect.DeepEqual(previous, ref) {
			return fmt.Errorf("conflicting chart_registry selections for chart %q in %s and %s; configure their shared selection in prepare-nico-lab-config.chart_registry", name, owners[name], stage)
		}
		selected[name], owners[name] = ref, stage
		return nil
	}
	for _, item := range releaseChartSelections(raw) {
		active := !enabled(item.config.Skip) && (item.config.Manage == nil || *item.config.Manage)
		if item.config.ChartPath != "" {
			// An explicit path is a source choice. External paths cannot be
			// touched by worktree hydration; known internal chart roots can be
			// protected using the helper's descendant-selection boundary.
			if prep.OutputPath == "" || !prep.ChartRegistry.IsEnabled() {
				continue
			}
			relative, err := filepath.Rel(filepath.Clean(prep.OutputPath), filepath.Clean(item.config.ChartPath))
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				continue
			}
			matched := ""
			for _, candidate := range releaseChartSelections(raw) {
				// A checkout from before NICo moved the Flow chart is the same chart.
				if relative == filepath.FromSlash(candidate.path) || (candidate.name == "nico-flow" && relative == filepath.FromSlash(nico.LegacyFlowChartPath)) {
					matched = candidate.name
					break
				}
			}
			if matched == "" || matched == "nico" {
				return fmt.Errorf("%s.chart_path is inside prepare-nico-lab-config.output_path but cannot be protected as a known leaf chart; place this source override outside the prepared worktree or disable preparation chart_registry", item.stage)
			}
			off := false
			if err := put(matched, charttypes.Reference{Enabled: &off}, item.stage+".chart_path"); err != nil {
				return err
			}
			requiresPreparation = requiresPreparation || active
			continue
		}
		policy := item.config.ChartRegistry
		primary := charttypes.Reference{Repository: policy.Repository, Version: policy.Version}
		if explicitChartEnabled(policy.Enabled, policy.EnabledInherited) {
			primary.Enabled = policy.Enabled
		}
		// Per-chart fields are more specific than the release-wide choice.
		local := (charttypes.Config{Charts: policy.Charts}).WithDefaults(charttypes.Config{Charts: map[string]charttypes.Reference{item.name: primary}})
		for name, ref := range local.Charts {
			ref = explicitChartReference(ref)
			if ref == (charttypes.Reference{}) {
				continue
			}
			if active && prep.OutputPath != "" {
				source := item.config.SourcePath
				if source == "" {
					source = conf.ConfigureNico.SourcePath
				}
				if source != "" && filepath.Clean(source) != filepath.Clean(prep.OutputPath) {
					return fmt.Errorf("%s.chart_registry requires its source_path (or configure-nico.source_path) to match prepare-nico-lab-config.output_path; use an explicit chart_path to select a separate source chart", item.stage)
				}
			}
			if ref.Enabled != nil && *ref.Enabled && prep.ChartRegistry.Enabled != nil && !*prep.ChartRegistry.Enabled {
				return fmt.Errorf("%s.chart_registry enables chart %q while prepare-nico-lab-config.chart_registry is disabled; enable preparation chart_registry and disable unrelated charts individually", item.stage, name)
			}
			if err := put(name, ref, item.stage); err != nil {
				return err
			}
			requiresPreparation = requiresPreparation || active
		}
	}
	prep.ChartRegistry = (charttypes.Config{Charts: selected}).WithDefaults(prep.ChartRegistry)
	if err := prep.ChartRegistry.Validate(); err != nil {
		return fmt.Errorf("prepare-nico-lab-config.chart_registry: %w", err)
	}
	if requiresPreparation {
		prep.RequiredChartSelection = prep.ChartSelectionFingerprint()
	}
	return nil
}
