// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package local_identity

import (
	"context"
	_ "embed"
	"fmt"
	"path"
	"strconv"
	"strings"

	local_identity_types "github.com/nvidia/dante/src/dante/pkg/dsx/local_identity/types"
)

//go:embed stop.sh
var stopScript string

// DestroyResult names what a teardown checks and removes; see local_identity_types.
type DestroyResult = local_identity_types.DestroyResult

// DestroyRequest removes the local identity services from the target host.
type DestroyRequest struct {
	DataDir string
	// Purge also deletes DataDir: the lab CA, OpenBao data, the init record
	// and the Keycloak realm file. Without it a later deploy reuses them.
	Purge bool
}

// ValidateDestroyRequest refuses a data directory that is not a clean
// absolute path at least two levels below the root, since purge deletes it.
func ValidateDestroyRequest(req DestroyRequest) error {
	d := req.DataDir
	if !path.IsAbs(d) || path.Clean(d) != d || strings.Count(d, "/") < 2 || strings.ContainsAny(d, " \t\r\n\x00'\"$`\\") {
		return fmt.Errorf("data_dir %q must be a clean absolute path at least two levels below /", d)
	}
	return nil
}

// Destroy removes the OpenBao and Keycloak containers and, with Purge, the
// data directory. It is idempotent. In dry-run it validates the request and
// reports what it would remove without connecting to the host.
func (c Client) Destroy(ctx context.Context, req DestroyRequest) (DestroyResult, error) {
	if err := ValidateDestroyRequest(req); err != nil {
		return DestroyResult{}, err
	}
	result := DestroyResult{DataDir: req.DataDir, Containers: []string{"dante-local-keycloak", "dante-local-openbao"}, Purge: req.Purge}
	if c.DryRun {
		result.Validation = "dry-run"
		return result, nil
	}
	if c.remote == nil {
		return result, fmt.Errorf("local identity client is not connected")
	}
	if err := c.remote.Run(ctx, stopScript, map[string]string{"IDENTITY_DIR": req.DataDir, "PURGE": strconv.FormatBool(req.Purge)}); err != nil {
		return result, fmt.Errorf("stop local identity services: %w", err)
	}
	result.Validation = "removed"
	return result, nil
}
