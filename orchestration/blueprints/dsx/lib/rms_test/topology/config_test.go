// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package topology

import (
	"bytes"
	"testing"

	"gopkg.in/yaml.v3"
	"gotest.tools/v3/assert"
)

func TestGenerateVRNVL72ProducesDeterministic42RackTopology(t *testing.T) {
	first, err := GenerateVRNVL72(42)
	assert.NilError(t, err)
	second, err := GenerateVRNVL72(42)
	assert.NilError(t, err)
	assert.Assert(t, bytes.Equal(first, second))

	generated := document{}
	assert.NilError(t, yaml.Unmarshal(first, &generated))
	assert.Equal(t, len(generated.Equipment), 5+42*(1+powerShelfCount+1+computeCount+switchCount))
	assert.Equal(t, len(generated.ManagementNetworks), 42)

	labels := map[string]struct{}{}
	addresses := map[string]struct{}{}
	switches := 0
	for _, item := range generated.Equipment {
		_, duplicate := labels[item.Label]
		assert.Assert(t, !duplicate, "duplicate equipment label %s", item.Label)
		labels[item.Label] = struct{}{}
		if item.Type == "vera-rubin-nvl-switch-tray" {
			switches++
		}
		for _, networkInterface := range item.ManagementInterfaces {
			address := networkInterface.Assignment.Address
			_, duplicate := addresses[address]
			assert.Assert(t, !duplicate, "duplicate management address %s", address)
			addresses[address] = struct{}{}
		}
	}
	assert.Equal(t, len(addresses), 42*40)
	assert.Equal(t, switches, 42*switchCount)
	assert.Equal(t, generated.ManagementNetworks[41].CIDR, "198.19.10.64/26")
}

func TestGenerateVRNVL72RejectsUnsupportedRackCount(t *testing.T) {
	_, err := GenerateVRNVL72(0)
	assert.ErrorContains(t, err, "between 1 and 42")
	_, err = GenerateVRNVL72(43)
	assert.ErrorContains(t, err, "between 1 and 42")
}
