// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"context"
	"testing"

	"gotest.tools/v3/assert"
)

func TestServiceQuotasBasics(t *testing.T) {
	checkSkip(t)
	c := newClient(t)
	quotas, err := c.GetServiceQuotas(context.Background(), GetServiceQuotasRequest{})
	assert.NilError(t, err)

	checks := map[string][]string{
		"ec2": []string{
			"Running On-Demand G and VT instances",
		},
		"vpc": []string{
			"VPCs per Region",
		},
		"eks": []string{
			"Clusters",
		},
	}
	for service, goals := range checks {
		qs, ok := quotas.ServiceQuotas[service]
		assert.Assert(t, ok, "service %s missing", service)
		for _, g := range goals {
			_, ok = qs[g]
			assert.Assert(t, ok, "service %s missing target %s", service, g)
		}
	}
	for service, qs := range quotas.ServiceQuotas {
		t.Logf("service: %s", service)
		for k, v := range qs {
			t.Logf("	%s: %f", k, v)
		}
	}
}
