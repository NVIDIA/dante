// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
	"github.com/nvidia/dante/src/dante/pkg/dsx/site_secrets"
)

//go:embed preflight.sh
var preflightScript string

type PreflightResult = ncpdk_types.PreflightResult

// Preflight checks on the target that every image and chart of a render's
// inventory is served by its registry (manifest or chart metadata) with the
// NGC API key (for NGC) or anonymously. It
// returns an error that lists each one that cannot. In dry-run it checks
// nothing.
func (c Client) Preflight(ctx context.Context, inventory site_secrets.Inventory, ngcAPIKey string) (PreflightResult, error) {
	result := PreflightResult{Images: len(inventory.Images), Charts: len(inventory.Charts)}
	if c.DryRun {
		result.Validation = "dry-run"
		return result, nil
	}
	if c.remote == nil {
		return result, fmt.Errorf("NCPDK client is not connected")
	}
	images, err := json.Marshal(inventory.Images)
	if err != nil {
		return result, err
	}
	charts, err := json.Marshal(inventory.Charts)
	if err != nil {
		return result, err
	}
	output, err := c.remote.Run(ctx, preflightScript, map[string]string{"IMAGES_JSON": string(images), "CHARTS_JSON": string(charts), "NGC_API_KEY": ngcAPIKey})
	if err != nil {
		return result, fmt.Errorf("check that the render's images and charts can be pulled: %w", err)
	}
	if err := decodeMarker(output, "NCPDK_PREFLIGHT_RESULT ", &result); err != nil {
		return result, err
	}
	if len(result.Failed) > 0 {
		result.Validation = "failed"
		return result, fmt.Errorf("%d of %d images and charts of the render are not served with the configured credentials: %s",
			len(result.Failed), result.Images+result.Charts, strings.Join(result.Failed, "; "))
	}
	result.Validation = "pullable"
	return result, nil
}
