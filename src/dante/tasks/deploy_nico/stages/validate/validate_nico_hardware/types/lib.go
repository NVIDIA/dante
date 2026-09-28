// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_hardware

type Check struct {
	Name           string `yaml:"name" helptext:"Descriptive name for the BMC, Redfish, DHCP, PXE, or DPU endpoint"`
	Address        string `yaml:"address" helptext:"TCP host and port to probe"`
	TimeoutSeconds int    `yaml:"timeout_seconds" default:"5" helptext:"Connection timeout for this endpoint"`
}

type Config struct {
	Skip   *bool   `yaml:"skip" default:"false" helptext:"If true, skip NICo hardware-network validation"`
	Checks []Check `yaml:"checks" helptext:"Hardware-facing TCP endpoints that must be reachable from the DANTE host"`
}

type CheckResult struct {
	Name       string `yaml:"name"`
	Address    string `yaml:"address"`
	Reachable  bool   `yaml:"reachable"`
	DurationMS int64  `yaml:"duration_ms"`
}

type Result struct {
	Checks []CheckResult `yaml:"checks"`
}
