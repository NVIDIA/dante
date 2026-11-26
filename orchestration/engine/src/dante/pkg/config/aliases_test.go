// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package config

import (
	"os"
	"testing"

	"gotest.tools/v3/assert"
)

// We have a fixed heirarchy of env vars to load a value from
// 1. The dante special key
// 2. in order, the aliases specifed in the envalias tag
// In order to test this, let's set them all one at a time,
// moving from last-to-load to first-to-load
// and then make sure the latest set one is the one we load from the env.
func TestAliasesOrdering(t *testing.T) {
	testYaml := `
ngc:
    api_key: ""

`
	cases := []struct {
		eVar string
	}{
		{
			eVar: "NGC_PERSONAL_API_KEY",
		},
		{
			eVar: "NGC_CLI_API_KEY",
		},
		{
			eVar: "DANTE_NGC_API_KEY",
		},
	}
	for _, tc := range cases {
		os.Unsetenv(tc.eVar)
	}

	for _, tc := range cases {
		t.Logf("Testing case: %s=%s", tc.eVar, tc.eVar)
		os.Setenv(tc.eVar, tc.eVar)

		c := createConfig(t, testYaml)
		c, err := applyConfiguredDefaults(c)
		assert.NilError(t, err)

		assert.DeepEqual(t, c.NGC.APIKey, tc.eVar)
	}
}

func TestSSHUserAlias(t *testing.T) {
	t.Setenv("SSH_USER", "spark-user")

	testYaml := `
ssh:
    ip_address: "spark-2"
    user: ""
    password: ""
`

	c := createConfig(t, testYaml)

	assert.DeepEqual(t, c.SSH.User, "spark-user")
}
