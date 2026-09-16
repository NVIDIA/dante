// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package stratumsim

import (
	"testing"

	"github.com/nvidia/dante/src/dante/pkg/dsx/nico"
	"gotest.tools/v3/assert"
)

func TestDryRunOpenAPIContractSupportsStratumSIMUIData(t *testing.T) {
	op, err := validateNICoUIDataOpenAPIContract(nico.LifecycleRequest{OpenAPISpec: []byte(nico.DryRunOpenAPIContract), OpenAPISource: "dry-run"})
	assert.NilError(t, err)
	assert.Assert(t, op.Passed)
}
