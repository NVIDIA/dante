// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package nvcf

import (
	"fmt"
	"os"
	"testing"

	"github.com/kelseyhightower/envconfig"
	"gotest.tools/v3/assert"

	ngc_types "github.com/nvidia/dante/src/dante/pkg/ngc/types"
	types "github.com/nvidia/dante/src/dante/pkg/nvcf/types"
)

var (
	// Global config objects
	nvcfConfig types.Config
	ngcConfig  ngc_types.Config
)

func TestMain(m *testing.M) {
	if os.Getenv("DANTE_TEST_NVCF_PKG") == "" {
		fmt.Println("Skipping NVCF Tests - tests disabled (DANTE_TEST_NVCF_PKG)")
		os.Exit(0)
	}

	// Load configs using envconfig to apply defaults
	err := envconfig.Process("dante", &nvcfConfig)
	if err != nil {
		fmt.Printf("Failed to load NVCF config from environment: %v\n", err)
		os.Exit(1)
	}

	err = envconfig.Process("dante", &ngcConfig)
	if err != nil {
		fmt.Printf("Failed to load NGC config from environment: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Testing with Endpoint Info: %+v", nvcfConfig)

	// Override with environment variables
	ngcConfig.APIKey = os.Getenv("NGC_CLI_API_KEY")
	if ngcConfig.APIKey == "" {
		fmt.Println("Skipping NVCF Tests - no api key passed (NGC_CLI_API_KEY)")
		os.Exit(0)
	}
	ngcConfig.Org = os.Getenv("NGC_ORG")
	ngcConfig.Team = os.Getenv("NGC_TEAM")
	nvcfConfig.NCAId = os.Getenv("NCA_ID")
	if nvcfConfig.NCAId == "" {
		nvcfConfig.NCAId = "nvcf-default"
	}
	nvcfConfig.AdminToken = os.Getenv("ADMIN_TOKEN")

	// Set mode to direct for direct API tests
	nvcfConfig.Mode = "direct"

	os.Exit(m.Run())
}

func TestGetPath(t *testing.T) {
	cases := []struct {
		Name     string
		Prefix   string
		Org      string
		Team     string
		Suffix   string
		Expected string
	}{
		{
			Name:     "basic",
			Prefix:   "/v1",
			Org:      "foo",
			Team:     "bar",
			Suffix:   "/nvcf",
			Expected: "/v1/orgs/foo/teams/bar/nvcf",
		},
		{
			Name:     "no-team",
			Prefix:   "/v2",
			Org:      "foo",
			Team:     "",
			Suffix:   "/nvcf",
			Expected: "/v2/orgs/foo/nvcf",
		},
		{
			Name:     "no-prefix",
			Prefix:   "",
			Org:      "foo",
			Team:     "",
			Suffix:   "/funky",
			Expected: "/orgs/foo/funky",
		},
		{
			Name:     "no-suffix",
			Prefix:   "/v1",
			Org:      "foo",
			Team:     "bar",
			Suffix:   "",
			Expected: "/v1/orgs/foo/teams/bar",
		},
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			client := Client{Org: c.Org, Team: c.Team}
			p := client.getNGCPath(c.Prefix, c.Suffix)
			assert.Equal(t, p, c.Expected)
		})

	}
}
