// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package validate_nico_api

type Config struct {
	Skip               *bool  `yaml:"skip" default:"false" helptext:"If true, skip NICo API validation"`
	URL                string `yaml:"url" helptext:"Complete NICo readiness or API URL to request"`
	ExpectedStatus     int    `yaml:"expected_status" default:"200" helptext:"Required HTTP response status"`
	TimeoutSeconds     int    `yaml:"timeout_seconds" default:"15" helptext:"HTTP request timeout"`
	InsecureSkipVerify *bool  `yaml:"insecure_skip_verify" default:"false" helptext:"Allow an explicitly trusted lab endpoint with a self-signed TLS certificate"`
}

type Result struct {
	URL        string `yaml:"url"`
	StatusCode int    `yaml:"status_code"`
	DurationMS int64  `yaml:"duration_ms"`
}
