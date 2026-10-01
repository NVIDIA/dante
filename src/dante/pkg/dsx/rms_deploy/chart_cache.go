// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package rms_deploy

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"time"

	charttypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
)

type chartHydrator interface {
	HydrateCharts(context.Context, string, charttypes.Config) error
}

var stagedChartDirectory = regexp.MustCompile(`^dante-rms-chart\.[A-Za-z0-9]{8}$`)

// prepareDeploymentChart keeps the source checkout pristine: hydration replaces
// only a private staged chart, before any deployment-specific values are applied.
func (c Client) prepareDeploymentChart(ctx context.Context, req Request) (Request, func(), error) {
	noop := func() {}
	if !req.ChartRegistry.IsEnabled() {
		return req, noop, nil
	}
	for _, ref := range req.ChartRegistry.SkipReferences {
		if ref == req.ChartPath {
			return req, noop, nil
		}
	}
	cluster, ok := c.Kube.(chartHydrator)
	if !ok || c.remote == nil {
		return req, noop, fmt.Errorf("rms chart cache requires a remote client with chart hydration support")
	}
	output, err := c.remote.Run(ctx, stageDeploymentChartScript, map[string]string{"DANTE_RMS_CHART_SOURCE": req.ChartPath})
	if err != nil {
		return req, noop, fmt.Errorf("stage RMS chart for registry lookup: %w", err)
	}
	chart := marker(output, "DANTE_RMS_CHART_PATH")
	work := path.Dir(chart)
	if !path.IsAbs(chart) || path.Clean(chart) != chart || path.Base(chart) != "chart" || !stagedChartDirectory.MatchString(path.Base(work)) {
		return req, noop, fmt.Errorf("rms chart staging did not report a private chart directory")
	}
	cleanup := func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = c.remote.Run(cleanupCtx, `rm -rf -- "${DANTE_RMS_CHART_WORK}"`+"\n", map[string]string{"DANTE_RMS_CHART_WORK": work})
	}
	if err := cluster.HydrateCharts(ctx, chart, req.ChartRegistry); err != nil {
		cleanup()
		return req, noop, fmt.Errorf("resolve RMS chart from registry: %w", err)
	}
	req.ChartPath = chart
	return req, cleanup, nil
}

const stageDeploymentChartScript = `set -euo pipefail
umask 077
[ -d "${DANTE_RMS_CHART_SOURCE}" ] && [ -f "${DANTE_RMS_CHART_SOURCE}/Chart.yaml" ] || { echo 'RMS source chart directory is absent' >&2; exit 1; }
work=$(mktemp -d "${TMPDIR:-/tmp}/dante-rms-chart.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
mkdir "$work/chart"
cp -a -- "${DANTE_RMS_CHART_SOURCE}/." "$work/chart/"
printf 'DANTE_RMS_CHART_PATH=%s/chart\n' "$work"
trap - EXIT
`
