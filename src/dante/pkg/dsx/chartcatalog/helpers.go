// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package chartcatalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcache"
	cachetypes "github.com/nvidia/dante/src/dante/pkg/dsx/chartcache/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/chartcatalog/types"
)

// This explicit release recipe is restricted to the known inaccessible original
// package. Destination authentication failures are never UpstreamHTTPError.
func allowsSourceRelease(chart types.RemoteChart, err error) bool {
	var upstream *chartcache.UpstreamHTTPError
	return chart.Name == "nats-event-bus" && chart.Version == "2.9.0" &&
		strings.TrimSuffix(chart.Repository, "/") == "https://helm.ngc.nvidia.com/0837451325059433/components-dev" &&
		errors.As(err, &upstream) && upstream.StatusCode == 403 && upstream.Host == "helm.ngc.nvidia.com"
}

func packageExchangeRelease(ctx context.Context, config types.Config, ops operations, version string) (string, chartcache.Chart, error) {
	source := config.Sources["exchange"]
	checkout := filepath.Join(config.WorkDir, "sources", "exchange")
	if err := ops.checkout(source, checkout); err != nil {
		return "", chartcache.Chart{}, err
	}
	// Preserve the sibling file dependency while excluding every untracked or
	// generated deployment value from the release package.
	pristine, err := ops.snapshot(ctx, config.WorkDir, checkout, []string{"deploy/nats-event-bus", "auth-callout/deploy"})
	if err != nil {
		return "", chartcache.Chart{}, err
	}
	defer os.RemoveAll(pristine)
	return ops.packageRelease(ctx, config.ChartRegistry, filepath.Join(pristine, "deploy", "nats-event-bus"), filepath.Join(config.WorkDir, "packages", "exchange-release"), version, source.Repository, source.Revision)
}

func fetchOriginal(ctx context.Context, config cachetypes.Config, chart types.RemoteChart, destination string) (string, error) {
	if archive, found, err := chartcache.Pull(ctx, config, chart.Name, chart.Version, destination); err != nil || found {
		return archive, err
	}
	source := strings.TrimSuffix(chart.Repository, "/") + "#" + chart.Name
	if strings.HasPrefix(chart.Repository, "oci://") {
		source = strings.TrimSuffix(chart.Repository, "/") + "/" + chart.Name
	}
	return chartcache.Fetch(ctx, config, source, chart.Version, destination)
}

func variantArchive(ctx context.Context, config types.Config, ops operations, archive string) (string, chartcache.Chart, error) {
	data, err := os.ReadFile(archive)
	if err != nil {
		return "", chartcache.Chart{}, err
	}
	meta, err := ops.metadata(ctx, archive)
	if err != nil {
		return "", meta, err
	}
	stage, err := os.MkdirTemp(config.WorkDir, ".dependency-source-")
	if err != nil {
		return "", meta, err
	}
	defer os.RemoveAll(stage)
	if err = extractArchive(data, stage); err != nil {
		return "", meta, err
	}
	digest, err := payloadDigest(data, 0)
	if err != nil {
		return "", meta, err
	}
	return ops.packageSource(ctx, config.ChartRegistry, filepath.Join(stage, meta.Name), filepath.Join(config.WorkDir, "packages", "dependencies", fmt.Sprintf("%x", digest)))
}

func variantChart(ctx context.Context, config types.Config, ops operations, chart *types.Chart) error {
	archive, meta, err := variantArchive(ctx, config, ops, chart.Archive)
	if err != nil {
		return err
	}
	reference, version, err := config.ChartRegistry.Resolve(meta.Name, meta.Version)
	if err != nil {
		return err
	}
	if version != meta.Version {
		return fmt.Errorf("a version override prevents disambiguating bundled dependency %s", meta.Name)
	}
	chart.Archive = archive
	chart.SourceVersion = meta.SourceVersion
	chart.SourceDigest = meta.SourceDigest
	chart.Version = version
	chart.Reference = reference + ":" + strings.ReplaceAll(version, "+", "_")
	return nil
}

func packageSource(ctx context.Context, config cachetypes.Config, source, destination string) (string, chartcache.Chart, error) {
	return chartcache.PackageSourceWithRegistry(ctx, config, source, destination)
}
