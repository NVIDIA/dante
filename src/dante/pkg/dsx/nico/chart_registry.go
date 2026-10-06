// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	danteexec "github.com/nvidia/dante/src/dante/pkg/exec"
	"strings"
)

func (c Client) WithChartRegistry(config charttypes.Config) Client {
	c.chartRegistry = config
	return c
}

func (c Client) WithoutChartRegistry() Client {
	enabled := false
	c.chartRegistry.Enabled = &enabled
	return c
}

func (c Client) wrapChartScript(script string, env map[string]string) (string, map[string]string, error) {
	if strings.Contains(script, "DANTE_CHART_HELPER_PY") {
		wrapped, err := c.wrapRuntimeImages(script)
		return wrapped, env, err
	}
	wrapped, extra, err := chartcache.WrapScript(script, c.chartRegistry)
	if err != nil {
		return "", nil, err
	}
	merged := make(map[string]string, len(env)+len(extra))
	for key, value := range env {
		merged[key] = value
	}
	for key, value := range extra {
		merged[key] = value
	}
	if danteexec.DefaultExecMode == "dry-run" {
		for key := range merged {
			if isSensitiveEnvironmentKey(key) {
				merged[key] = "DRY_RUN_REDACTED"
			}
		}
	}
	wrapped, err = c.wrapRuntimeImages(wrapped)
	return wrapped, merged, err
}
