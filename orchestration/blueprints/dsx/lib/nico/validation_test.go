// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nico

import (
	"fmt"
	"testing"

	"gotest.tools/v3/assert"
)

func TestValidationResultFromRemoteOutputRejectsPartialResources(t *testing.T) {
	tests := []struct {
		name   string
		kind   string
		marker string
	}{
		{name: "missing resource", kind: "Deployment", marker: "0,0,0,not found"},
		{name: "stale generation", kind: "Deployment", marker: "1,1,0,ready replicas 1/1; observed generation 4/5"},
		{name: "insufficient replicas", kind: "StatefulSet", marker: "3,2,0,ready replicas 2/3; observed generation 5/5"},
		{name: "zero endpoints", kind: "Service", marker: "1,0,0,ready endpoints 0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := ValidationRequest{Resources: []ResourceCheck{{
				Component: "component", Kind: test.kind, Namespace: "namespace", Name: "resource", Required: true,
			}}}
			result := validationResultFromRemoteOutput(req, fmt.Sprintf("DANTE_NICO_RESOURCE_0=%s\n", test.marker), false)
			assert.Assert(t, !result.Passed)
			assert.Equal(t, len(result.Resources), 1)
			assert.Assert(t, !result.Resources[0].Passed)
		})
	}
}

func TestValidationResultFromRemoteOutputAcceptsMissingOptionalResource(t *testing.T) {
	req := ValidationRequest{Resources: []ResourceCheck{{
		Component: "optional", Kind: "Deployment", Namespace: "namespace", Name: "optional", Required: false,
	}}}
	result := validationResultFromRemoteOutput(req, "DANTE_NICO_RESOURCE_0=0,0,0,not found\n", false)
	assert.Assert(t, result.Passed)
	assert.Assert(t, result.Resources[0].Passed)
	assert.Equal(t, result.Resources[0].Message, "not found")
}
