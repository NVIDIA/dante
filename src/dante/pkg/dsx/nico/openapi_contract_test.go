// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"os"
	"path/filepath"
	"testing"

	"gotest.tools/v3/assert"
)

func TestLoadOpenAPIContractUsesCanonicalCheckoutRelativePath(t *testing.T) {
	root := t.TempDir()
	specPath := filepath.Join(root, filepath.FromSlash(OpenAPISpecPath))
	assert.NilError(t, os.MkdirAll(filepath.Dir(specPath), 0o755))
	assert.NilError(t, os.WriteFile(specPath, []byte("openapi: 3.1.0\npaths: {}\n"), 0o644))

	contract, err := NewClient("").LoadOpenAPIContract(root)
	assert.NilError(t, err)
	assert.Equal(t, contract.Path, specPath)
	assert.Equal(t, string(contract.Document), "openapi: 3.1.0\npaths: {}\n")
}

func TestResolveRemoteOpenAPIContractPathNeverUsesLocalWorkspace(t *testing.T) {
	resolved := resolveOpenAPIContractPath("/home/devtech2/nico/infra-controller-fork-dante-lab", true)
	assert.Equal(t, resolved, "/home/devtech2/nico/infra-controller-fork-dante-lab/rest-api/openapi/spec.yaml")
}

func TestDryRunOpenAPIContractSupportsStratumSIMUIData(t *testing.T) {
	op, err := validateNICoUIDataOpenAPIContract(LifecycleRequest{OpenAPISpec: []byte(dryRunOpenAPIContract), OpenAPISource: "dry-run"})
	assert.NilError(t, err)
	assert.Assert(t, op.Passed)
}
