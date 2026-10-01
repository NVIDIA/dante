// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package kube

import (
	"context"
	"fmt"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
)

// WithChartRegistry configures a copy, preserving other clients' registry policy.
func (c *Client) WithChartRegistry(config charttypes.Config) *Client {
	copy := *c
	if runner, ok := copy.runner.(unsupportedChartRegistryRunner); ok {
		copy.runner = runner.Runner
	}
	if runner, ok := copy.runner.(remoteRunner); ok {
		runner.chartRegistry = config
		copy.runner = runner
	} else if config.IsEnabled() {
		copy.runner = unsupportedChartRegistryRunner{Runner: copy.runner}
	}
	return &copy
}

// Alternate transports must implement chart caching explicitly. They may
// continue to run Kubernetes operations, but must not silently bypass a
// caller's selected Helm registry policy.
type unsupportedChartRegistryRunner struct{ Runner }

func (r unsupportedChartRegistryRunner) Run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "helm" {
		return nil, fmt.Errorf("cluster runner does not support the configured Helm chart registry")
	}
	if r.Runner == nil {
		return nil, fmt.Errorf("cluster command runner is required")
	}
	return r.Runner.Run(ctx, input, args...)
}

func (r unsupportedChartRegistryRunner) RunHelmWithKustomize(context.Context, []byte, []byte, ...string) ([]byte, error) {
	return nil, fmt.Errorf("cluster runner does not support the configured Helm chart registry")
}

func (r remoteRunner) wrapChartCommand(command string, input []byte, config charttypes.Config) (string, []byte, error) {
	if !config.IsEnabled() {
		return command, input, nil
	}
	// Keep MicroK8s' kube credentials while routing Helm through the cache helper.
	executable := "'helm'"
	prefix := `export PATH="$HOME/.local/bin:$HOME/bin:/usr/local/bin:/snap/bin:$PATH"` + "\n"
	if r.microk8s {
		executable = "'microk8s' 'helm3'"
		prefix += "export DANTE_CHART_REAL_HELM_JSON='[\"microk8s\",\"helm3\"]'\n"
	}
	command = strings.ReplaceAll(command, "exec "+executable+" ", `exec "$DANTE_CHART_WORK/bin/helm" `)
	wrapped, payload, err := chartcache.WrapStdin(command, config, input)
	return prefix + wrapped, payload, err
}

// HydrateCharts operates only on a caller-owned pristine staging tree, before
// deployment values or patches are applied. Credentials travel over SSH stdin.
func (c *Client) HydrateCharts(ctx context.Context, root string, config charttypes.Config) error {
	if err := config.Validate(); err != nil {
		return err
	}
	if !config.IsEnabled() {
		return nil
	}
	if c.DryRun || danteexec.DefaultExecMode == "dry-run" {
		return danteexec.RecordActionEvent("DSX chart hydration", map[string]any{"repository": config.Repository})
	}
	runner, ok := c.runner.(remoteRunner)
	if !ok {
		return fmt.Errorf("cluster runner does not support chart hydration")
	}
	command, input, err := runner.wrapChartCommand(chartcache.HydrationCommand(root), nil, config)
	if err != nil {
		return err
	}
	_, err = runner.runCommand(ctx, input, command, "helm", "hydrate")
	return err
}
