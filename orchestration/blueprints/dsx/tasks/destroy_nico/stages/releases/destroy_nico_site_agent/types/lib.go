// SPDX-FileCopyrightText: Copyright (c) 2026 NVIDIA CORPORATION & AFFILIATES. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package destroy_nico_site_agent

type Config struct {
	Skip               *bool `yaml:"skip" default:"false" helptext:"If true, skip NICo site-agent cleanup"`
	Confirm            *bool `yaml:"confirm" default:"false" helptext:"Required acknowledgement for destructive NICo site-agent cleanup"`
	WaitTimeoutSeconds int   `yaml:"wait_timeout_seconds" default:"300" helptext:"Maximum time to wait for the Helm uninstall"`
}

type Result struct {
	Release string `yaml:"release"`
	Removed bool   `yaml:"removed"`
}
