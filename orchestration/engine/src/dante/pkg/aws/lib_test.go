// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package aws

import (
	"fmt"
	"os"
	"testing"

	types "github.com/nvidia/dante/src/dante/pkg/aws/types"
)

const (
	AwsTestKey = "DANTE_RUN_AWS_TESTS"
	AwsLongKey = "DANTE_RUN_LONG_AWS_TESTS"
)

func checkSkip(t *testing.T) {
	if os.Getenv(AwsLongKey) == "" {
		t.Skip("Skipping due to unset env var: " + AwsLongKey)
	}
}

func TestMain(m *testing.M) {
	if os.Getenv(AwsTestKey) == "" {
		fmt.Println("Skipping due to unset env var: " + AwsTestKey)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func newClient(t *testing.T) Client {
	return NewClient(types.Config{})
}
