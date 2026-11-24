// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package ncpdk

import (
	"context"
	_ "embed"
	"fmt"
	"path"
	"strings"

	ncpdk_types "github.com/nvidia/dante/src/dante/pkg/dsx/ncpdk/types"
)

//go:embed destroy_tools.sh
var destroyToolsScript string

type ToolsDestroyResult = ncpdk_types.ToolsDestroyResult

// ToolsRecord is the file in which install-ncpdk-tools records what it made
// under dir; destroy-ncpdk-tools acts only on it.
func ToolsRecord(dir string) string { return path.Join(dir, ".dante-ncpdk-tools.json") }

// ValidateToolsDestroy checks the install dir without connecting to the host.
func ValidateToolsDestroy(dir string) error {
	if err := validateDir("NCPDK install dir", dir); err != nil {
		return err
	}
	if strings.Count(dir, "/") < 2 {
		return fmt.Errorf("NCPDK install dir %s is too close to the root to remove from", dir)
	}
	return nil
}

// DestroyTools removes what install-ncpdk-tools recorded in dir: its host
// links that still point into dir/tools, and its folders under dir. The
// materializer image stays in Docker. Each removal is checked; on a failure it returns an
// error and keeps the record. Without a record it changes nothing. In
// dry-run it returns the record's path without touching the host.
func (c Client) DestroyTools(ctx context.Context, dir string) (ToolsDestroyResult, error) {
	if err := ValidateToolsDestroy(dir); err != nil {
		return ToolsDestroyResult{}, err
	}
	planned := ToolsDestroyResult{Dir: dir, Record: ToolsRecord(dir)}
	if c.DryRun {
		planned.Validation = "dry-run"
		return planned, nil
	}
	if c.remote == nil {
		return planned, fmt.Errorf("NCPDK client is not connected")
	}
	output, err := c.remote.Run(ctx, destroyToolsScript, map[string]string{"NCPDK_DIR": dir})
	if err != nil {
		return planned, fmt.Errorf("destroy the NCPDK tools: %w", err)
	}
	result := planned
	if err := decodeMarker(output, "NCPDK_TOOLS_DESTROY_RESULT ", &result); err != nil {
		return planned, err
	}
	result.Validation = result.State
	return result, nil
}
